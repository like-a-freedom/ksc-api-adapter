package kscapi

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strconv"
	"strings"
	"time"
)

// LicenseObservation deliberately excludes serial numbers, activation data,
// raw key material and customer-specific fields.
type LicenseObservation struct {
	Ref                 string     `json:"ref,omitempty"`
	Product             string     `json:"product,omitempty"`
	ApplicationID       *int       `json:"application_id,omitempty"`
	SuiteID             *int       `json:"suite_id,omitempty"`
	Capacity            *int       `json:"capacity,omitempty"`
	CurrentHosts        *int       `json:"current_hosts,omitempty"`
	NextHosts           *int       `json:"next_hosts,omitempty"`
	InstalledOnServer   *bool      `json:"installed_on_server,omitempty"`
	LimitDate           *time.Time `json:"limit_date,omitempty"`
	NearestExpiration   *time.Time `json:"nearest_expiration,omitempty"`
	Subscription        *bool      `json:"subscription,omitempty"`
	SubscriptionEnd     *time.Time `json:"subscription_end,omitempty"`
	SubscriptionEndType *int       `json:"subscription_end_type,omitempty"`
	SubscriptionState   *int       `json:"subscription_state,omitempty"`
}

// LicenseHostObservation contains the host attributes documented for
// LicenseKeys.AcquireKeyHosts. It intentionally excludes the license serial.
type LicenseHostObservation struct {
	HostName            string
	GroupID             *int
	DisplayName         string
	GroupName           string
	Current             *bool
	Expiration          *time.Time
	InstalledAt         *time.Time
	Product             string
	Version             string
	PendingSubscription *bool
}

func (c *Client) LicenseObservations(ctx context.Context, b *Budget, offset, limit int) (RecordWindow, error) {
	return c.readLicenseObservations(ctx, b, offset, limit, false)
}

func (c *Client) LicenseObservationsWithSelectors(ctx context.Context, b *Budget, offset, limit int, selector func(int, string) (string, error)) (RecordWindow, []string, error) {
	if selector == nil {
		return RecordWindow{}, nil, ErrMalformedResponse
	}
	window, err := c.readLicenseObservations(ctx, b, offset, limit, true)
	if err != nil {
		return window, nil, err
	}
	selectors := make([]string, len(window.Rows))
	for i, row := range window.Rows {
		serial, err := licenseObservationSerial(row)
		if err != nil {
			return RecordWindow{}, nil, err
		}
		selectors[i], err = selector(offset+i, serial)
		delete(row, "KLLIC_SERIAL")
		if err != nil || selectors[i] == "" {
			return RecordWindow{}, nil, ErrMalformedResponse
		}
	}
	return window, selectors, nil
}

func (c *Client) readLicenseObservations(ctx context.Context, b *Budget, offset, limit int, includeSerial bool) (RecordWindow, error) {
	fields := []string{
		"KLLIC_APP_ID", "KLLIC_PROD_SUITE_ID", "KLLIC_PROD_NAME", "KLLIC_LIC_COUNT",
		"KLLIC_NHOSTS_ASCURRENT", "KLLIC_NHOSTS_ASNEXT", "KLLICSRV_KEY_INSTALLED",
		"KLLIC_LIMIT_DATE", "KLLIC_NEAREST_EXPIRATION_DATE", "KLLIC_LICTYPE_IS_SUBSCRIPTION",
		"KLLIC_SUBSCRINFO_ENDDATE", "KLLIC_SUBSCRINFO_ENDDATETYPE", "KLLIC_SUBSCRINFO_STATE",
	}
	if includeSerial {
		fields = append(fields, "KLLIC_SERIAL")
	}
	input, err := BuildLicenseEnumKeysRequest(fields, []string{"KLLIC_SERIAL"}, nil, 60)
	if err != nil {
		return RecordWindow{}, err
	}
	source := recordSource{
		open: MethodLicenseKeysEnumKeys, read: MethodGroupSyncIterGetNextItems, release: MethodGroupSyncIterRelease,
		handle: "wstrIterator", forwardCount: "lKeyCount", container: "pData", rows: "KLCSP_ITERATOR_ARRAY",
	}
	return c.readRecords(ctx, b, source, input, offset, limit)
}

// LicenseObservationHosts reads one bounded range for one selected license.
// The serial is used only as AcquireKeyHosts input and is never part of a row.
func (c *Client) LicenseObservationHosts(ctx context.Context, b *Budget, licenseOffset, offset, limit int, verifySerial func(string) bool) (RecordWindow, error) {
	if verifySerial == nil {
		return RecordWindow{}, ErrLicenseSelectorMismatch
	}
	if b == nil || !b.valid() || b.reserveRPCs != 0 {
		return RecordWindow{}, ErrInvalidBudget
	}
	if b.ReserveRPCs < 2 {
		if b.MaxRPCs < 2 {
			return RecordWindow{}, ErrBudgetExceeded
		}
		b.ReserveRPCs = 2
	}
	licenseWindow, err := c.readLicenseObservations(ctx, b, licenseOffset, 1, true)
	if err != nil {
		return RecordWindow{}, err
	}
	if len(licenseWindow.Rows) != 1 {
		return RecordWindow{}, ErrLicenseSelectorMismatch
	}
	serial, err := licenseObservationSerial(licenseWindow.Rows[0])
	if err != nil || !verifySerial(serial) {
		return RecordWindow{}, ErrLicenseSelectorMismatch
	}
	fields := []string{
		"KLLICSRV_HOSTNAME", "KLLICSRV_HOSTDN", "KLLICSRV_HOST_GRPID", "KLLICSRV_HOST_GRPNAME",
		"KLLICSRV_HOST_CURRENT", "KLLICSRV_EXPIRATION_TIME", "KLLICSRV_INSTALL_TIME",
		"KLLICSRV_PRODUCT", "KLLICSRV_VERSION", "KLLIC_LIC_IS_PENDING_SUBSCRIPTION",
	}
	input, err := BuildLicenseAcquireKeyHostsRequest(map[string]any{"KLLIC_SERIAL": serial}, fields, []string{"KLLICSRV_HOSTNAME"}, nil, 60)
	if err != nil {
		return RecordWindow{}, err
	}
	source := recordSource{
		open: MethodLicenseKeysAcquireKeyHosts, read: MethodGroupSyncIterGetNextItems, release: MethodGroupSyncIterRelease,
		handle: "wstrIterator", forwardCount: "lKeyCount", container: "pData", rows: "KLCSP_ITERATOR_ARRAY",
	}
	return c.readRecords(ctx, b, source, input, offset, limit)
}

var ErrLicenseSelectorMismatch = errors.New("kscapi: license selector does not match the current record")

func licenseObservationSerial(row map[string]jsontext.Value) (string, error) {
	serial, _, err := optionalString(row["KLLIC_SERIAL"])
	if err != nil || serial == nil || strings.TrimSpace(*serial) == "" {
		return "", ErrMalformedResponse
	}
	return *serial, nil
}

func DecodeLicenseHostObservation(row map[string]jsontext.Value) (LicenseHostObservation, error) {
	r := rowReader{values: row}
	groupID, groupErr := licenseHostGroupID(row["KLLICSRV_HOST_GRPID"])
	data := LicenseHostObservation{
		HostName: r.text("KLLICSRV_HOSTNAME"), DisplayName: r.text("KLLICSRV_HOSTDN"),
		GroupID: groupID, GroupName: r.text("KLLICSRV_HOST_GRPNAME"),
		Current: r.boolean("KLLICSRV_HOST_CURRENT"), Expiration: r.instant("KLLICSRV_EXPIRATION_TIME"),
		InstalledAt: r.instant("KLLICSRV_INSTALL_TIME"), Product: r.text("KLLICSRV_PRODUCT"),
		Version: r.text("KLLICSRV_VERSION"), PendingSubscription: r.boolean("KLLIC_LIC_IS_PENDING_SUBSCRIPTION"),
	}
	if r.err != nil || groupErr != nil || strings.TrimSpace(data.HostName) == "" || data.Current == nil {
		return LicenseHostObservation{}, ErrMalformedResponse
	}
	return data, nil
}

func licenseHostGroupID(raw jsontext.Value) (*int, error) {
	if len(raw) == 0 || raw.Kind() == 'n' {
		return nil, nil
	}
	if raw.Kind() == '"' {
		value, _, err := optionalString(raw)
		if err != nil || value == nil {
			return nil, ErrMalformedResponse
		}
		id, err := strconv.Atoi(*value)
		if err != nil || id < 0 || strconv.Itoa(id) != *value {
			return nil, ErrMalformedResponse
		}
		return &id, nil
	}
	value, err := optionalInt(raw)
	if err != nil || value == nil || *value < 0 {
		return nil, ErrMalformedResponse
	}
	return value, nil
}

func DecodeLicenseObservation(row map[string]jsontext.Value) (LicenseObservation, error) {
	r := rowReader{values: row}
	data := LicenseObservation{
		Product: r.text("KLLIC_PROD_NAME"), ApplicationID: r.integer("KLLIC_APP_ID"), SuiteID: r.integer("KLLIC_PROD_SUITE_ID"),
		Capacity: r.integer("KLLIC_LIC_COUNT"), CurrentHosts: r.integer("KLLIC_NHOSTS_ASCURRENT"), NextHosts: r.integer("KLLIC_NHOSTS_ASNEXT"),
		InstalledOnServer: r.boolean("KLLICSRV_KEY_INSTALLED"),
		LimitDate:         r.instant("KLLIC_LIMIT_DATE"), NearestExpiration: r.instant("KLLIC_NEAREST_EXPIRATION_DATE"),
		Subscription:    r.boolean("KLLIC_LICTYPE_IS_SUBSCRIPTION"),
		SubscriptionEnd: r.instant("KLLIC_SUBSCRINFO_ENDDATE"), SubscriptionEndType: r.integer("KLLIC_SUBSCRINFO_ENDDATETYPE"),
		SubscriptionState: r.integer("KLLIC_SUBSCRINFO_STATE"),
	}
	if data.Subscription == nil || !*data.Subscription {
		data.SubscriptionEnd = nil
		data.SubscriptionEndType = nil
		data.SubscriptionState = nil
	} else if data.SubscriptionEndType == nil || *data.SubscriptionEndType != 2 || data.SubscriptionState == nil || (*data.SubscriptionState != 0 && *data.SubscriptionState != 2 && *data.SubscriptionState != 3) {
		data.SubscriptionEnd = nil
	}
	if r.err != nil || data == (LicenseObservation{}) {
		return LicenseObservation{}, ErrMalformedResponse
	}
	for _, count := range []*int{data.Capacity, data.CurrentHosts, data.NextHosts} {
		if count != nil && *count < 0 {
			return LicenseObservation{}, ErrMalformedResponse
		}
	}
	return data, nil
}
