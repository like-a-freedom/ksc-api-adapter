package kscapi

import (
	"context"
	"encoding/json/jsontext"
	"strings"
)

// AccountID is scoped to the current server. It is not a security principal
// reference and cannot be used with account administration operations.
type AccountID [16]byte

type DeviceAccount struct {
	ID                             AccountID
	Login, Principal, Domain, Name string
}

func (c *Client) LookupDeviceUsers(ctx context.Context, b *Budget, login, domain string, offset, limit int) (RecordWindow, error) {
	escaped := literal(login)
	filter := `(&(ul_bUser = 1)(ul_nVServer = 0)(|(ul_wstrSamAccountName = "` + escaped + `")(ul_wstrPrincipalName = "` + escaped + `"))`
	if domain != "" {
		filter += `(ul_wstrDomainSAM = "` + literal(domain) + `")`
	}
	return c.view(ctx, b, "GlobalUsersListSrvViewName", filter+")",
		[]string{"ul_llTrusteeId", "ul_bUser", "ul_nVServer", "ul_binId", "ul_wstrPrincipalName", "ul_wstrSamAccountName", "ul_wstrDomainSAM", "ul_wstrDisplayName"},
		[]EventOrderField{{Name: "ul_llTrusteeId", Asc: true}}, map[string]any{}, offset, limit)
}

func DecodeDeviceAccount(row map[string]jsontext.Value, login, domain string) (DeviceAccount, error) {
	r := rowReader{values: row}
	data := DeviceAccount{
		Login: r.text("ul_wstrSamAccountName"), Principal: r.text("ul_wstrPrincipalName"),
		Domain: r.text("ul_wstrDomainSAM"), Name: r.text("ul_wstrDisplayName"),
	}
	user := r.boolean("ul_bUser")
	vs := r.integer("ul_nVServer")
	id, err := deliveryDecodeBinary(row["ul_binId"])
	if err != nil || len(id) != len(data.ID) || r.err != nil || user == nil || !*user || vs == nil || *vs != 0 {
		return DeviceAccount{}, ErrMalformedResponse
	}
	if !strings.EqualFold(data.Login, login) && !strings.EqualFold(data.Principal, login) || domain != "" && !strings.EqualFold(data.Domain, domain) {
		return DeviceAccount{}, ErrMalformedResponse
	}
	data.ID = AccountID(id)
	if data.ID == (AccountID{}) {
		return DeviceAccount{}, ErrMalformedResponse
	}
	return data, nil
}
