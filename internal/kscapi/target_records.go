package kscapi

import (
	"context"
	"strings"
)

// TargetRecords reads only explicitly named records on the current server.
// The result is keyed by name because KSC can return targets in any order.
func (c *Client) TargetRecords(ctx context.Context, b *Budget, trace [16]byte, hosts, fields []string) (map[string]HostRow, error) {
	if len(hosts) == 0 || len(hosts) > 100 {
		return nil, ErrInvalidTransportCfg
	}
	wanted := make(map[string]bool, len(hosts))
	for _, host := range hosts {
		if wanted[host] || strings.TrimSpace(host) == "" || strings.ContainsAny(host, "*?[]\x00") {
			return nil, ErrInvalidTransportCfg
		}
		wanted[host] = true
	}
	page, err := c.SearchHosts(ctx, b, trace, FindHostsRequest{
		explicitHosts: hosts, Fields: fields, RowsLimit: len(hosts) + 1, AccessorLifetimeSec: 60,
	})
	if err != nil {
		return nil, err
	}
	if page.CleanupErr != nil {
		return nil, page.CleanupErr
	}
	if !page.Exhausted || page.Count != len(page.Rows) || page.Count > len(hosts) {
		return nil, ErrMalformedResponse
	}
	rows := make(map[string]HostRow, len(page.Rows))
	for _, row := range page.Rows {
		if !wanted[row.HostName] || row.VServerID == nil || *row.VServerID != 0 || row.GroupID == nil || *row.GroupID < 0 {
			return nil, ErrMalformedResponse
		}
		wanted[row.HostName] = false
		rows[row.HostName] = row
	}
	return rows, nil
}

func explicitHostFilter(names []string) string {
	var filter strings.Builder
	filter.WriteString("(|")
	for _, name := range names {
		filter.WriteString("(" + AttrHostName + ` = "` + literal(name) + `")`)
	}
	filter.WriteByte(')')
	return filter.String()
}
