package kscapiadapter_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestWorkflowSoftwareCatalogAndSelectedDeviceInventory(t *testing.T) {
	key, group, refs := workflowIdentity(t, []searchFixtureRow{searchRow("host-a", "agent-a", 55, 0)})
	catalogRow := `{"type":"params","value":{"nId":7,"strID":"catalog/7","wstrDisplayName":"Desk Catalog App","wstrDisplayVersion":"12.4","wstrPublisher":"Vendor","nHostCount":8,"wstrUninstall":"never-return"}}`
	installedRows := `{"type":"params","value":{"ProductID":"product/3","DisplayName":"Desk Tool","DisplayVersion":"12.4","Publisher":"Vendor","InstallDate":"20260220","UninstallString":"never-return"}},` +
		`{"type":"params","value":{"ProductID":"product/1","DisplayName":"Desk App","DisplayVersion":"12.4","Publisher":"Vendor","InstallDate":"bad-date"}},` +
		`{"type":"params","value":{"ProductID":"product/2","DisplayName":"Other App","DisplayVersion":"12.4"}}`
	var catalogRequest string
	var inventoryRequest string
	var productSearchRequest string
	c, peer := newWorkflowClient(t, key, nil, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/SrvView.ResetIterator":
			catalogRequest = string(call.Body)
			return workflowViewRoute(t, w, call, []string{catalogRow}, 3)
		case "/api/v1.0/SrvView.GetRecordCount", "/api/v1.0/SrvView.GetRecordRange", "/api/v1.0/SrvView.ReleaseIterator":
			return workflowViewRoute(t, w, call, []string{catalogRow}, 3)
		case "/api/v1.0/HostGroup.GetHostInfo":
			writeResponse(t, w, workflowHostInfo("host-a", "agent-a", 55))
		case "/api/v1.0/InventoryApi.GetHostInvProducts":
			inventoryRequest = string(call.Body)
			writeResponse(t, w, `{"PxgRetVal":{"GNRL_EA_PARAM_1":[`+installedRows+`]}}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeResponse(t, w, `{"PxgRetVal":55}`)
		case "/api/v1.0/HostGroup.FindHosts":
			productSearchRequest = string(call.Body)
			writeResponse(t, w, `{"PxgRetVal":2,"strAccessor":"workflow-product-search"}`)
		case "/api/v1.0/ChunkAccessor.Release":
			writeResponse(t, w, `{}`)
		default:
			return false
		}
		return true
	})
	defer closeAdapterClient(t, c)
	limit := 1
	catalog, err := c.Inventory().Catalog(context.Background(), adapter.SoftwareQuery{
		PageRequest: adapter.PageRequest{Offset: 1, Limit: &limit}, Name: "Desk", Version: "12.4",
	})
	if err != nil || catalog.Scope != "catalog" || catalog.Freshness != "unknown" || catalog.ReadAt.IsZero() || catalog.Total != 3 || catalog.Returned != 1 || !catalog.HasMore || catalog.NextOffset == nil || *catalog.NextOffset != 2 || catalog.Coverage != adapter.CoverageTruncated || len(catalog.Items) != 1 {
		t.Fatalf("catalog page=%+v err=%v", catalog, err)
	}
	catalogID, ok := c.VerifyResourceRef(catalog.Items[0].Ref.String(), adapter.RefKindSoftware)
	if !ok || catalogID != "catalog/7" || catalog.Items[0].HostCount == nil || *catalog.Items[0].HostCount != 8 {
		t.Fatalf("catalog item=%+v, id=%q", catalog.Items[0], catalogID)
	}
	var request struct {
		View   string `json:"wstrViewName"`
		Filter string `json:"wstrFilter"`
	}
	if err := json.Unmarshal([]byte(catalogRequest), &request); err != nil {
		t.Fatalf("decode catalog request: %v", err)
	}
	if request.View != "InvSrvViewName" {
		t.Errorf("catalog view=%q", request.View)
	}
	for _, token := range []string{`wstrDisplayName = "*Desk*"`, `wstrDisplayVersion = "12.4"`} {
		if !strings.Contains(request.Filter, token) {
			t.Errorf("catalog query omitted %q: %s", token, request.Filter)
		}
	}

	installed, err := c.Inventory().Software(context.Background(), refs[0], adapter.SoftwareQuery{
		PageRequest: adapter.PageRequest{Offset: 1, Limit: &limit}, Name: "desk", Version: "12.4",
	})
	if err != nil || installed.Scope != "device" || installed.Total != 2 || installed.Returned != 1 || installed.HasMore || installed.Coverage != adapter.CoverageComplete || len(installed.Items) != 1 {
		t.Fatalf("device inventory page=%+v err=%v", installed, err)
	}
	item := installed.Items[0]
	productID, ok := c.VerifyResourceRef(item.Ref.String(), adapter.RefKindSoftware)
	if !ok || productID != "product/3" || item.Name != "Desk Tool" || item.Version != "12.4" || item.InstalledOn != "2026-02-20" {
		t.Fatalf("device inventory returned wrong selected product: %+v id=%q", item, productID)
	}
	if !strings.Contains(inventoryRequest, `"szwHostId":"host-a"`) {
		t.Fatalf("inventory read was not bound to selected host: %s", inventoryRequest)
	}
	encoded, err := json.Marshal(installed)
	if err != nil || strings.Contains(string(encoded), "never-return") || strings.Contains(string(encoded), "bad-date") {
		t.Fatalf("inventory response leaked unused fields: %s (%v)", encoded, err)
	}
	if count(peer.Calls(), "/api/v1.0/InventoryApi.GetHostInvProducts") != 1 {
		t.Fatal("selected device inventory was not read exactly once")
	}
	matches, err := c.Devices().Search(context.Background(), adapter.DeviceQuery{
		Group: group, SoftwareRef: &item.Ref, CountOnly: true,
	})
	var reverseQuery struct {
		Filter string `json:"wstrFilter"`
	}
	if decodeErr := json.Unmarshal([]byte(productSearchRequest), &reverseQuery); decodeErr != nil {
		t.Fatalf("decode product search request: %v", decodeErr)
	}
	if err != nil || matches.Total == nil || *matches.Total != 2 || !strings.Contains(reverseQuery.Filter, `KLHST_INVENTORY_PRODUCT_STRID = "product/3"`) {
		t.Fatalf("selected product did not reverse-match devices: page=%+v err=%v request=%s", matches, err, productSearchRequest)
	}
}

func TestWorkflowSoftwareRejectsReplacedDeviceBeforeInventoryRead(t *testing.T) {
	key, _, refs := workflowIdentity(t, []searchFixtureRow{searchRow("host-a", "agent-old", 55, 0)})
	c, peer := newWorkflowClient(t, key, nil, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		if call.Method == "/api/v1.0/HostGroup.GetHostInfo" {
			writeResponse(t, w, workflowHostInfo("host-a", "agent-replaced", 55))
			return true
		}
		if call.Method == "/api/v1.0/InventoryApi.GetHostInvProducts" {
			writeResponse(t, w, `{"PxgRetVal":{"GNRL_EA_PARAM_1":[{"type":"params","value":{"ProductID":"private-product","DisplayName":"Private App"}}]}}`)
			return true
		}
		return false
	})
	defer closeAdapterClient(t, c)
	page, err := c.Inventory().Software(context.Background(), refs[0], adapter.SoftwareQuery{})
	if !isWorkflowCode(err, adapter.ErrNotFound) || len(page.Items) != 0 || count(peer.Calls(), "/api/v1.0/InventoryApi.GetHostInvProducts") != 0 {
		t.Fatalf("replaced device inventory leaked: page=%+v err=%v calls=%v", page, err, peer.Calls())
	}
}
