package kscapi

import (
	"context"
	"encoding/json/jsontext"
	"time"
)

// LicenseObservation deliberately excludes serial numbers, activation data,
// raw key material and customer-specific fields.
type LicenseObservation struct {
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

func (c *Client) LicenseObservations(ctx context.Context, b *Budget, offset, limit int) (RecordWindow, error) {
	fields := []string{
		"KLLIC_APP_ID", "KLLIC_PROD_SUITE_ID", "KLLIC_PROD_NAME", "KLLIC_LIC_COUNT",
		"KLLIC_NHOSTS_ASCURRENT", "KLLIC_NHOSTS_ASNEXT", "KLLICSRV_KEY_INSTALLED",
		"KLLIC_LIMIT_DATE", "KLLIC_NEAREST_EXPIRATION_DATE", "KLLIC_LICTYPE_IS_SUBSCRIPTION",
		"KLLIC_SUBSCRINFO_ENDDATE", "KLLIC_SUBSCRINFO_ENDDATETYPE", "KLLIC_SUBSCRINFO_STATE",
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
