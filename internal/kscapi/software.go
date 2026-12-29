package kscapi

import (
	"context"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"time"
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

// ProductVersion keeps the settings namespace separate from the installed build.
type ProductVersion struct {
	Product     string     `json:"product"`
	Schema      string     `json:"schema_version"`
	Name        string     `json:"name,omitempty"`
	Version     string     `json:"version,omitempty"`
	InstalledAt *time.Time `json:"installed_at,omitempty"`
	UpgradedAt  *time.Time `json:"upgraded_at,omitempty"`
}

func DecodeProductVersions(raw jsontext.Value) ([]ProductVersion, error) {
	products, err := taskUnwrapParamsOrObject(raw)
	if err != nil {
		return nil, err
	}
	items := make([]ProductVersion, 0, len(products))
	for _, name := range slices.Sorted(maps.Keys(products)) {
		versions, err := taskUnwrapParamsOrObject(products[name])
		if err != nil || name == "" {
			return nil, ErrMalformedResponse
		}
		for _, schema := range slices.Sorted(maps.Keys(versions)) {
			data, err := taskUnwrapParamsOrObject(versions[schema])
			if err != nil || schema == "" {
				return nil, ErrMalformedResponse
			}
			r := rowReader{values: data}
			item := ProductVersion{Product: name, Schema: schema, Name: r.text("DisplayName"),
				Version: r.text("ProdVersion"), InstalledAt: r.instant("InstallTime"), UpgradedAt: r.instant("LastUpdateTime")}
			if r.err != nil {
				return nil, ErrMalformedResponse
			}
			items = append(items, item)
		}
	}
	return items, nil
}
