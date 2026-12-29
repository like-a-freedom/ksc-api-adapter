package kscapiadapter

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"slices"
	"strings"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// SoftwareQuery filters reported applications by display name and version.
type SoftwareQuery struct {
	PageRequest
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

// SoftwareItem identifies a single KSC inventory product. InstalledOn is a
// calendar date on a device. HostCount is available only in the server catalog.
type SoftwareItem struct {
	Ref         ResourceRef `json:"ref"`
	Name        string      `json:"name,omitempty"`
	Version     string      `json:"version,omitempty"`
	Publisher   string      `json:"publisher,omitempty"`
	InstalledOn string      `json:"installed_on,omitempty"`
	HostCount   *int        `json:"host_count,omitempty"`
}

// SoftwarePage separates when the adapter read KSC from when the endpoint
// last reported its software. This source does not establish collection time.
type SoftwarePage struct {
	ListPage[SoftwareItem]
	Scope     string    `json:"scope"`
	ReadAt    time.Time `json:"read_at"`
	Freshness string    `json:"freshness"`
}

func softwarePage(items []SoftwareItem, scope string, offset int, window kscapi.RecordWindow) SoftwarePage {
	return SoftwarePage{ListPage: listPage(items, offset, window), Scope: scope, ReadAt: time.Now().UTC(), Freshness: "unknown"}
}

// Catalog searches the software registry visible to the current operator.
func (inv *Inventory) Catalog(ctx context.Context, q SoftwareQuery) (SoftwarePage, error) {
	if inv == nil {
		return SoftwarePage{}, configError("inventory operations require a configured client", nil)
	}
	limit, err := q.size(inv.client)
	if err != nil {
		return SoftwarePage{}, err
	}
	if err = searchText(q.Name, q.Version); err != nil {
		return SoftwarePage{}, err
	}
	var page SoftwarePage
	c := inv.client
	err = c.runExtOp(ctx, OpSearchSoftware, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		window, err := c.native.SoftwareCatalog(ctx, b, q.Name, q.Version, q.Offset, limit)
		if err != nil {
			return err
		}
		items := make([]SoftwareItem, 0, len(window.Rows))
		for _, row := range window.Rows {
			data, err := kscapi.DecodeCatalogRow(row)
			if err != nil {
				return err
			}
			ref, err := c.EncodeResourceRef(RefKindSoftware, data.ProductID)
			if err != nil {
				return kscapi.ErrMalformedResponse
			}
			items = append(items, SoftwareItem{Ref: ref, Name: data.Name, Version: data.Version, Publisher: data.Publisher, HostCount: data.HostCount})
		}
		page = softwarePage(items, "catalog", q.Offset, window)
		return nil
	})
	if err != nil {
		return SoftwarePage{}, upstreamError("could not search software catalog", err)
	}
	return page, nil
}

// Software reads the reported device inventory. KSC returns the device list in
// one response, subject to transport limits. Filter and order before paging.
func (inv *Inventory) Software(ctx context.Context, ref DeviceRef, q SoftwareQuery) (SoftwarePage, error) {
	if inv == nil {
		return SoftwarePage{}, configError("inventory operations require a configured client", nil)
	}
	limit, err := q.size(inv.client)
	if err != nil {
		return SoftwarePage{}, err
	}
	if err = searchText(q.Name, q.Version); err != nil {
		return SoftwarePage{}, err
	}
	products, err := readDeviceData(ctx, inv.client, OpReadSoftware, ref, inv.client.native.GetHostInvProducts)
	if err != nil {
		return SoftwarePage{}, err
	}
	name := strings.ToLower(q.Name)
	products = slices.DeleteFunc(products, func(p kscapi.InvProduct) bool {
		return name != "" && !strings.Contains(strings.ToLower(stringOrEmpty(p.DisplayName)), name) ||
			q.Version != "" && stringOrEmpty(p.DisplayVersion) != q.Version
	})
	slices.SortFunc(products, func(a, b kscapi.InvProduct) int { return cmp.Compare(a.ProductID, b.ProductID) })
	n := len(products)
	start := min(q.Offset, n)
	selected := products[start : start+min(limit, n-start)]
	items := make([]SoftwareItem, 0, len(selected))
	for _, p := range selected {
		ref, err := inv.client.EncodeResourceRef(RefKindSoftware, p.ProductID)
		if err != nil {
			return SoftwarePage{}, upstreamError("invalid inventory identity", kscapi.ErrMalformedResponse)
		}
		item := SoftwareItem{
			Ref: ref, Name: stringOrEmpty(p.DisplayName), Version: stringOrEmpty(p.DisplayVersion),
			Publisher: stringOrEmpty(p.Publisher),
		}
		if d, e := time.Parse("20060102", stringOrEmpty(p.InstallDate)); e == nil && d.Year() > 0 {
			item.InstalledOn = d.Format(time.DateOnly)
		}
		items = append(items, item)
	}
	return softwarePage(items, "device", q.Offset, kscapi.RecordWindow{Total: n}), nil
}

func readDeviceData[T any](ctx context.Context, c *Client, op Operation, ref DeviceRef, read func(context.Context, *kscapi.Budget, string) (T, error)) (T, error) {
	var out T
	err := c.runExtOp(ctx, op, 0, func(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace) error {
		row, err := c.resolveDevice(ctx, b, tr.ID, ref, op, ImpactRead)
		if err != nil {
			return err
		}
		out, err = read(ctx, b, row.HostName)
		return err
	})
	if err != nil {
		var empty T
		return empty, upstreamError("could not read device data", err)
	}
	return out, nil
}

// Products returns KSC product parameters after verifying the current agent.
func (d *Devices) Products(ctx context.Context, ref DeviceRef) (jsontext.Value, error) {
	if d == nil || d.client == nil {
		return nil, configError("device operations require a configured client", nil)
	}
	return readDeviceData(ctx, d.client, OpHostGroupGetHostProducts, ref, d.client.native.GetHostProductsParams)
}

// ProductVersion records a product build separately from its settings namespace.
type ProductVersion = kscapi.ProductVersion

type ProductVersionPage struct {
	ListPage[ProductVersion]
	ReadAt time.Time `json:"read_at"`
}

// ProductVersions selects version information from KSC-managed products.
func (d *Devices) ProductVersions(ctx context.Context, ref DeviceRef, q PageRequest) (ProductVersionPage, error) {
	if d == nil {
		return ProductVersionPage{}, configError("device operations require a configured client", nil)
	}
	limit, err := q.size(d.client)
	if err != nil {
		return ProductVersionPage{}, err
	}
	raw, err := d.Products(ctx, ref)
	if err != nil {
		return ProductVersionPage{}, err
	}
	products, err := kscapi.DecodeProductVersions(raw)
	if err != nil {
		return ProductVersionPage{}, upstreamError("could not read product versions", err)
	}
	start := min(q.Offset, len(products))
	items := products[start : start+min(limit, len(products)-start)]
	return ProductVersionPage{
		ListPage: listPage(items, q.Offset, kscapi.RecordWindow{Total: len(products)}),
		ReadAt:   time.Now().UTC(),
	}, nil
}
