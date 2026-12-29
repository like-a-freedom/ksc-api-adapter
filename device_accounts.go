package kscapiadapter

import (
	"context"
	"encoding/hex"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// AccountQuery requires a full login or principal name. Optional Domain
// narrows the lookup by the SAM domain.
type AccountQuery struct {
	PageRequest
	Login  string `json:"login"`
	Domain string `json:"domain,omitempty"`
}

// AccountMatch identifies a possible device owner or session user.
type AccountMatch struct {
	Ref       ResourceRef `json:"ref"`
	Login     string      `json:"login,omitempty"`
	Principal string      `json:"principal,omitempty"`
	Domain    string      `json:"domain,omitempty"`
	Name      string      `json:"name,omitempty"`
}

// UserConstraint keeps device ownership separate from an open session.
type UserConstraint struct {
	Ref      ResourceRef `json:"ref"`
	Relation string      `json:"relation"`
}

func (u *UserConstraint) clone() *UserConstraint {
	if u == nil {
		return nil
	}
	return new(*u)
}

func (c *Client) constrainUser(criteria *kscapi.HostCriteria, filter UserConstraint) error {
	encoded, ok := c.VerifyResourceRef(filter.Ref.String(), RefKindDeviceAccount)
	if !ok {
		return invalidReference()
	}
	raw, e := hex.DecodeString(encoded)
	if e != nil || len(raw) != len(kscapi.AccountID{}) || kscapi.AccountID(raw) == (kscapi.AccountID{}) {
		return invalidReference()
	}
	switch filter.Relation {
	case "owner":
		criteria.Owner = new(kscapi.AccountID(raw))
	case "open_session":
		criteria.SessionUser = new(kscapi.AccountID(raw))
	default:
		return apiError(ErrInvalidRequest, "expected owner or open_session", nil)
	}
	return nil
}

// Accounts looks up candidates, leaving any ambiguity visible to the caller.
func (d *Devices) Accounts(ctx context.Context, q AccountQuery) (ListPage[AccountMatch], error) {
	var page ListPage[AccountMatch]
	if d == nil {
		return page, configError("device operations require a configured client", nil)
	}
	limit, err := q.size(d.client)
	if err != nil {
		return page, err
	}
	if q.Login == "" || searchText(q.Login, q.Domain) != nil {
		return page, apiError(ErrInvalidRequest, "expected an exact login or principal name", nil)
	}
	err = d.client.runExtOp(ctx, OpSearchDeviceUsers, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		window, e := d.client.native.LookupDeviceUsers(ctx, b, q.Login, q.Domain, q.Offset, limit)
		if e != nil {
			return e
		}
		items := make([]AccountMatch, 0, len(window.Rows))
		for _, row := range window.Rows {
			data, e := kscapi.DecodeDeviceAccount(row, q.Login, q.Domain)
			if e != nil {
				return e
			}
			ref, e := d.client.EncodeResourceRef(RefKindDeviceAccount, hex.EncodeToString(data.ID[:]))
			if e != nil {
				return kscapi.ErrMalformedResponse
			}
			items = append(items, AccountMatch{Ref: ref, Name: data.Name, Login: data.Login, Principal: data.Principal, Domain: data.Domain})
		}
		page = listPage(items, q.Offset, window)
		return nil
	})
	if err != nil {
		return ListPage[AccountMatch]{}, upstreamError("could not identify device users", err)
	}
	return page, nil
}
