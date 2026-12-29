package kscapiadapter

import (
	"context"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// LicenseObservation holds selected license facts without serial numbers.
type LicenseObservation = kscapi.LicenseObservation

// Search returns the visible KSC license records. Host assignments, capacity
// and functionality counts are distinct observations.
func (l *Licensing) Search(ctx context.Context, q PageRequest) (ListPage[LicenseObservation], error) {
	var page ListPage[LicenseObservation]
	if l == nil {
		return page, configError("licensing operations require a configured client", nil)
	}
	limit, err := q.size(l.client)
	if err != nil {
		return page, err
	}
	err = l.client.runExtOp(ctx, OpSearchLicenses, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		window, err := l.client.native.LicenseObservations(ctx, b, q.Offset, limit)
		if err != nil {
			return err
		}
		items := make([]LicenseObservation, 0, len(window.Rows))
		for _, row := range window.Rows {
			item, e := kscapi.DecodeLicenseObservation(row)
			if e != nil {
				return e
			}
			items = append(items, item)
		}
		page = listPage(items, q.Offset, window)
		return nil
	})
	if err != nil {
		return ListPage[LicenseObservation]{}, upstreamError("could not list license observations", err)
	}
	return page, nil
}

// IsLicenseFunctionality checks the functionality codes accepted by KSC.
func IsLicenseFunctionality(code uint32) bool { return kscapi.IsValidLicenseFunctionality(code) }
