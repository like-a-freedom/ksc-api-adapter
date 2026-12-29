package kscapi

import (
	"encoding/json/jsontext"
	"fmt"
	"math"
	"net/netip"
	"strings"
	"time"
)

// KSC 17 host attributes. Visibility, contact and Network Agent status are
// independent observations, none of them timestamps a completed synchronization.
const (
	AttrHostFlags        = "KLHST_WKS_STATUS"
	AttrFromUnassigned   = "KLHST_WKS_FROM_UNASSIGNED"
	AttrManagedElsewhere = "KLHST_MANAGED_OTHER_SERVER"
	AttrAgentVersion     = "KLHST_WKS_NAG_VERSION"
	AttrAgentConnected   = "KLHST_WKS_LAST_NAGENT_CONNECTED"
	AttrOperatingSystem  = "KLHST_WKS_OS_NAME"
	AttrPlatformType     = "KLHST_WKS_PTYPE"
	AttrOSVersionMajor   = "KLHST_WKS_OS_VER_MAJOR"
	AttrOSVersionMinor   = "KLHST_WKS_OS_VER_MINOR"
	AttrOSBuildNumber    = "KLHST_WKS_OS_BUILD_NUMBER"
	AttrInfoUpdatedAt    = "KLHST_WKS_LAST_INFOUDATE"
	AttrArchitecture     = "KLHST_WKS_CPU_ARCH"
	AttrHostIP           = "KLHST_WKS_IP"
	AttrHostCreated      = "KLHST_WKS_CREATED"
)

// PlatformTypeLinux is the observed KSC platform enum value for Linux.
const PlatformTypeLinux = 6

type HostAttributes struct {
	Flags            *int
	FromUnassigned   *bool
	ManagedElsewhere *bool
	AgentVersion     *string
	AgentConnected   *time.Time
	OS               *string
	PlatformType     *int
	OSVersionMajor   *int
	OSVersionMinor   *int
	OSBuildNumber    *int
	InfoUpdatedAt    *time.Time
	Architecture     *int
	IPv4             *string
	Created          *time.Time
	Null             map[string]bool
}

func (r *HostAttributes) decode(params map[string]jsontext.Value) error {
	var err error
	for _, field := range []string{AttrHostFlags, AttrFromUnassigned, AttrManagedElsewhere, AttrAgentVersion, AttrAgentConnected, AttrOperatingSystem, AttrPlatformType, AttrOSVersionMajor, AttrOSVersionMinor, AttrOSBuildNumber, AttrInfoUpdatedAt, AttrArchitecture, AttrHostIP, AttrHostCreated} {
		raw := params[field]
		if len(raw) == 0 {
			continue
		}
		if raw.Kind() == 'n' {
			if r.Null == nil {
				r.Null = make(map[string]bool)
			}
			r.Null[field] = true
			continue
		}
		switch field {
		case AttrHostFlags:
			r.Flags, err = optionalInt(raw)
		case AttrArchitecture:
			r.Architecture, err = optionalInt(raw)
		case AttrPlatformType:
			r.PlatformType, err = optionalInt(raw)
		case AttrOSVersionMajor:
			r.OSVersionMajor, err = optionalInt(raw)
		case AttrOSVersionMinor:
			r.OSVersionMinor, err = optionalInt(raw)
		case AttrOSBuildNumber:
			r.OSBuildNumber, err = optionalInt(raw)
		case AttrInfoUpdatedAt:
			r.InfoUpdatedAt, _, err = optionalDateTime(raw)
		case AttrFromUnassigned:
			r.FromUnassigned, err = optionalBool(raw)
		case AttrManagedElsewhere:
			r.ManagedElsewhere, err = optionalBool(raw)
		case AttrAgentVersion:
			r.AgentVersion, _, err = optionalString(raw)
		case AttrAgentConnected:
			r.AgentConnected, _, err = optionalDateTime(raw)
		case AttrHostCreated:
			r.Created, _, err = optionalDateTime(raw)
		case AttrOperatingSystem:
			r.OS, _, err = optionalString(raw)
		case AttrHostIP:
			n, ok, _, e := DecodePxgInt64(raw)
			if e != nil || !ok || n < math.MinInt32 || n > math.MaxUint32 {
				return ErrMalformedResponse
			}
			if n != 0 {
				r.IPv4 = new(DecodeIPv4LittleEndian(uint32(n)).String())
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// HostCriteria accepts typed fields and a selection read from QueriesStorage.
type HostCriteria struct {
	Owner, SessionUser *AccountID
	RecordID           string
	selection          string
	SoftwareID         string
	Name               string
	FQDN               string
	AgentVersion       string
	OS                 string
	Address            netip.Addr
	Status             *int
	Before             *time.Time
}

func (q HostCriteria) constrain(scope string) (string, error) {
	var parts []string
	for _, pair := range []struct{ field, value string }{{AttrDisplayName, q.Name}, {AttrFQDN, q.FQDN}, {AttrAgentVersion, q.AgentVersion}, {AttrOperatingSystem, q.OS}} {
		if pair.value != "" {
			parts = append(parts, fmt.Sprintf(`(%s = "%s")`, pair.field, strings.ReplaceAll(pair.value, `"`, `""`)))
		}
	}
	if q.selection != "" {
		parts = append(parts, q.selection)
	}
	if q.Owner != nil {
		parts = append(parts, fmt.Sprintf("(KLHST_WKS_OWNER_ID = 0x%x)", q.Owner[:]))
	}
	if q.SessionUser != nil {
		parts = append(parts, fmt.Sprintf("(KLHST_WKS_SESSION_USER_BINID = 0x%x)", q.SessionUser[:]))
	}
	if q.RecordID != "" {
		if strings.ContainsAny(q.RecordID, "*?[]\x00") {
			return "", ErrInvalidTransportCfg
		}
		parts = append(parts, `(KLHST_WKS_HOSTNAME = "`+literal(q.RecordID)+`")`)
	}
	if q.SoftwareID != "" {
		if strings.ContainsAny(q.SoftwareID, "*?[]\x00") {
			return "", ErrInvalidTransportCfg
		}
		parts = append(parts, `(KLHST_INVENTORY_PRODUCT_STRID = "`+literal(q.SoftwareID)+`")`)
	}
	if q.Address.IsValid() {
		n, e := EncodeIPv4LittleEndian(q.Address)
		if e != nil {
			return "", e
		}
		parts = append(parts, fmt.Sprintf("(%s = %d)", AttrHostIP, int32(n)))
	}
	if q.Status != nil {
		parts = append(parts, fmt.Sprintf("(%s = %d)", AttrStatusID, *q.Status))
	}
	if q.Before != nil {
		parts = append(parts, fmt.Sprintf(`(%s < T"%s")`, AttrLastVisible, q.Before.UTC().Format(time.DateTime)))
	}
	if len(parts) == 0 {
		return scope, nil
	}
	return "(&" + scope + strings.Join(parts, "") + ")", nil
}

// ApplySelection accepts only the completed expression from a computer query.
// Property-page fragments are not equivalent to the saved selection.
func (q *HostCriteria) ApplySelection(record QueryRecord) bool {
	if record.Type == nil || *record.Type != QueryTypeComputer {
		return false
	}
	query, _, err := optionalString(record.Data["Query"])
	if err != nil || query == nil {
		return false
	}
	value := strings.TrimSpace(*query)
	if !oneFilter(value) {
		return false
	}
	q.selection = value
	return true
}

// Verify that the stored expression stays inside one conjunction operand.
// Quoted parentheses and doubled quotes are data. KSC validates the grammar.
func oneFilter(s string) bool {
	if len(s) < 3 || s[0] != '(' || s[len(s)-1] != ')' {
		return false
	}
	depth := 0
	quoted := false
	for i, ch := range s {
		if ch == '"' {
			quoted = !quoted
			continue
		}
		if quoted {
			continue
		}
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i != len(s)-1 {
				return false
			}
		}
	}
	return !quoted && depth == 0
}
