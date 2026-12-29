package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const sampleInstalled = `{"type":"params","value":{"ProductID":"product/1-2","DisplayName":"Desk App","DisplayVersion":"12.4","Publisher":"Vendor","InstallDate":"20260220","UninstallString":"do-not-return","InstallDir":"unnecessary"}}`
const sampleInstalledOther = `{"type":"params","value":{"ProductID":"other/1","DisplayName":"Other","DisplayVersion":"9.1","InstallDate":"n/a"}}`
const sampleCatalog = `{"type":"params","value":{"nId":14,"strID":"product/1-2","wstrDisplayName":"Desk App","wstrDisplayVersion":"12.4","wstrPublisher":"Vendor","nHostCount":8,"wstrTotalUninstallString":"do-not-return"}}`
const catalogPath = "/v1/inventory/software/search"

func operationalPeer(t *testing.T, rows string, over testOverride) (*Handler, *adapter.Client, *kscapitest.Peer, string) {
	t.Helper()
	client, p := newHTTPTestClient(t, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) bool {
		if over != nil && over(w, r, call) {
			return true
		}
		switch call.Method {
		case "/api/v1.0/HostGroup.GetHostInfo":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"host-a","KLHST_INSTANCEID":"agent-a","KLHST_WKS_GROUPID":0,"KLVSRV_ID":0,"KLHST_WKS_DN":"Desk"}}`)
		case "/api/v1.0/InventoryApi.GetHostInvProducts":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"GNRL_EA_PARAM_1":[`+rows+`]}}`)
		case "/api/v1.0/InventoryApi.GetHostInvPatches":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"GNRL_EA_PARAM_1":[]}}`)
		case "/api/v1.0/SrvView.ResetIterator":
			writeHTTPResponse(t, w, `{"wstrIteratorId":"catalog-iterator"}`)
		case "/api/v1.0/SrvView.GetRecordCount":
			writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
		case "/api/v1.0/SrvView.GetRecordRange":
			writeHTTPResponse(t, w, `{"pRecords":{"KLCSP_ITERATOR_ARRAY":[`+sampleCatalog+`]}}`)
		case "/api/v1.0/SrvView.ReleaseIterator", "/api/v1.0/ChunkAccessor.Release":
			writeHTTPResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			kscapitest.WriteGroupInfo(t, w, call, "root")
		case "/api/v1.0/HostGroup.FindHosts":
			writeHTTPResponse(t, w, `{"PxgRetVal":2,"strAccessor":"accessor"}`)
		case "/api/v1.0/QueriesStorage.GetQuery":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLQRS_QUERY_TYPE":1,"KLQRS_QUERY_GUID":"guid-1","KLQRS_QUERY_DATA":{"type":"params","value":{"Name":"Lab","Query":"(KLHST_WKS_STATUS_ID=2)"}}}}`)
		default:
			return false
		}
		return true
	})
	t.Cleanup(func() { closeHTTPTestClient(t, client) })
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	dev := makeSignedTestDeviceRef(t, key, "http-test-generation", "host-a", "agent-a")
	return newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2), client, p, "/v1/devices/" + dev.String()
}

func TestOperationalReadsInventory(t *testing.T) {
	h, c, p, path := operationalPeer(t, sampleInstalledOther+","+sampleInstalled, nil)
	req := `{"name":"desk","version":"12.4","limit":1}`
	var ref string
	for _, url := range []string{path + "/software", catalogPath} {
		w := workflowRequest(h, "POST", url, req)
		var page struct {
			Items []struct {
				Ref, Name, Version, Publisher string
				Hosts                         *int   `json:"host_count"`
				Date                          string `json:"installed_on"`
			}
			ReadAt    time.Time `json:"read_at"`
			Total     int
			Freshness string
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Total != 1 || len(page.Items) != 1 {
			t.Fatalf("inventory status %d", w.Code)
		}
		item := page.Items[0]
		if item.Name != "Desk App" || item.Version != "12.4" || item.Publisher != "Vendor" || item.Ref == "" || page.ReadAt.IsZero() || page.Freshness != "unknown" {
			t.Error("wrong application or unsupported collection claim")
		}
		if url == catalogPath {
			if item.Hosts == nil || *item.Hosts != 8 || item.Ref != ref || item.Date != "" {
				t.Error("catalog identity or scope mismatch")
			}
		} else {
			if item.Date != "2026-02-20" || item.Hosts != nil {
				t.Error("incorrect per-device metadata")
			}
			ref = item.Ref
		}
		for _, s := range []string{"do-not-return", "unnecessary", "catalog-iterator", "collected_at"} {
			if strings.Contains(w.Body.String(), s) {
				t.Errorf("unexpected %q", s)
			}
		}
	}
	roots, err := c.Groups().Roots(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	w := workflowRequest(h, "POST", "/v1/devices/search", fmt.Sprintf(`{"group":"%s","software_ref":"%s","count_only":true}`, roots.Items[0].Ref, ref))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"total":2`) {
		t.Fatalf("inventory constraint HTTP %d", w.Code)
	}
	for _, call := range p.Calls() {
		if strings.HasSuffix(call.Method, "FindHosts") {
			var m map[string]any
			if json.Unmarshal(call.Body, &m) != nil || !strings.Contains(fmt.Sprint(m["wstrFilter"]), `(KLHST_INVENTORY_PRODUCT_STRID = "product/1-2")`) {
				t.Error("search not bound to exact product ID")
			}
		}
	}
	if countHTTPCalls(p.Calls(), "/api/v1.0/HostGroup.GetHostInfo") != 1 {
		t.Error("device identity not rechecked")
	}
}

func TestOperationalReadsIncompleteInventory(t *testing.T) {
	h, _, _, path := operationalPeer(t, "", nil)
	w := workflowRequest(h, "POST", path+"/software", `{}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"items":[]`) || !strings.Contains(w.Body.String(), `"freshness":"unknown"`) {
		t.Errorf("empty inventory status %d", w.Code)
	}
	h, _, _, path = operationalPeer(t, sampleInstalled+","+sampleInstalledOther, nil)
	for _, tc := range []struct {
		body   string
		status int
		want   string
	}{
		{`{"limit":1}`, 200, `"next_offset":1`}, {`{"limit":1,"offset":1}`, 200, `"name":"Desk App"`},
		{`{"offset":10000}`, 200, `"returned":0`}, {`{"name":"*"}`, 422, ""}, {`{"limit":0}`, 422, ""},
	} {
		r := workflowRequest(h, "POST", path+"/software", tc.body)
		if r.Code != tc.status || !strings.Contains(r.Body.String(), tc.want) || strings.Contains(r.Body.String(), "n/a") {
			t.Errorf("unexpected software page HTTP %d, want %d %q", r.Code, tc.status, tc.want)
		}
	}
	h, _, _, path = operationalPeer(t, `{"DisplayName":"No key"}`, nil)
	if r := workflowRequest(h, "POST", path+"/software", `{}`); r.Code != 502 {
		t.Error("malformed source reported as a successful read")
	}
}

func TestOperationalReadsReplacedAgent(t *testing.T) {
	h, _, p, path := operationalPeer(t, "", func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		if strings.HasSuffix(call.Method, "HostGroup.GetHostInfo") {
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"host-a","KLHST_INSTANCEID":"agent-b","KLHST_WKS_GROUPID":0,"KLVSRV_ID":0}}`)
			return true
		}
		return false
	})
	for _, p := range []string{"/inventory/products", "/inventory/patches", "/products"} {
		if w := perform(h, "GET", path+p, bearerCanary); w.Code != 404 {
			t.Errorf("%s returned %d for replaced agent", p, w.Code)
		}
	}
	if w := workflowRequest(h, "POST", path+"/software", `{}`); w.Code != 404 {
		t.Errorf("replaced device status %d", w.Code)
	}
	for _, call := range p.Calls() {
		if strings.Contains(call.Method, "InventoryApi.") || strings.Contains(call.Method, "GetHostProducts") {
			t.Error("read products of a different agent")
		}
	}
}

const sampleKSCProducts = `{"1103":{"type":"params","value":{"1.0.0.0":{"type":"params","value":{"DisplayName":"Network Agent","ProdVersion":"17.0.0.3992","InstallTime":{"type":"datetime","value":"2026-01-03T11:00:00Z"},"InstallationId":"do-not-return","FilePath":"private"}}}},"App":{"2.0":{"DisplayName":"App"}}}`

func productPeer(t *testing.T, products string) (*Handler, string) {
	t.Helper()
	h, _, _, dev := operationalPeer(t, "", func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		if !strings.HasSuffix(call.Method, "HostGroup.GetHostProducts") {
			return false
		}
		writeHTTPResponse(t, w, `{"PxgRetVal":`+products+`}`)
		return true
	})
	return h, dev + "/products"
}
func TestOperationalReadsProductVersions(t *testing.T) {
	h, path := productPeer(t, sampleKSCProducts)
	w := perform(h, "GET", path+"?view=versions", bearerCanary)
	if w.Code != 200 {
		t.Fatalf("product versions HTTP %d", w.Code)
	}
	raw := w.Body.String()
	for _, s := range []string{`"product":"1103"`, `"version":"17.0.0.3992"`, `"schema_version":"1.0.0.0"`, `"installed_at":"2026-01-03T11:00:00Z"`, `"returned":2`, `"read_at"`, `"coverage":"complete"`} {
		if !strings.Contains(raw, s) {
			t.Errorf("missing %s", s)
		}
	}
	for _, s := range []string{"private", "InstallationId", "do-not-return", `"version":"2.0"`} {
		if strings.Contains(raw, s) {
			t.Errorf("exposed or fabricated %q", s)
		}
	}
	for _, query := range []string{"?view=unknown", "?view=versions&view=raw", "?view=versions&host_name=different"} {
		if r := perform(h, "GET", path+query, bearerCanary); r.Code != 422 {
			t.Errorf("invalid selector HTTP %d", r.Code)
		}
	}
	h, path = productPeer(t, `{"1103":{"1.0":{"ProdVersion":45}}}`)
	if r := perform(h, "GET", path+"?view=versions", bearerCanary); r.Code != 502 {
		t.Error("wrong version type was silently accepted")
	}
}
