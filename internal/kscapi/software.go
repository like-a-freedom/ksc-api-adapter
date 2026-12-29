package kscapi

import (
	"context"
	"encoding/json/jsontext"
)

type CatalogRow struct {
	ProductID, Name, Version, Publisher string
	HostCount                           *int
}

func (c *Client) SoftwareCatalog(ctx context.Context, b *Budget, name, version string, offset, limit int) (RecordWindow, error) {
	var filter string
	if name != "" {
		filter = `(wstrDisplayName = "*` + literal(name) + `*")`
	}
	if version != "" {
		exact := `(wstrDisplayVersion = "` + literal(version) + `")`
		if filter == "" {
			filter = exact
		} else {
			filter = "(&" + filter + exact + ")"
		}
	}
	return c.view(ctx, b, "InvSrvViewName", filter,
		[]string{"nId", "strID", "wstrDisplayName", "wstrDisplayVersion", "wstrPublisher", "nHostCount"},
		[]EventOrderField{{Name: "nId", Asc: true}}, map[string]any{}, offset, limit)
}

func DecodeCatalogRow(row map[string]jsontext.Value) (CatalogRow, error) {
	r := rowReader{values: row}
	data := CatalogRow{
		ProductID: r.text("strID"), Name: r.text("wstrDisplayName"),
		Version: r.text("wstrDisplayVersion"), Publisher: r.text("wstrPublisher"),
		HostCount: r.integer("nHostCount"),
	}
	if r.err != nil || data.ProductID == "" || data.HostCount != nil && *data.HostCount < 0 {
		return CatalogRow{}, ErrMalformedResponse
	}
	return data, nil
}
