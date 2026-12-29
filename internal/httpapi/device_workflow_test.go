package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const sampleSubgroups = `{"PxgRetVal":[{"type":"params","value":{"id":7,"name":"Branch","groups":[{"type":"params","value":{"id":8,"name":"Desk"}}]}}]}`

type searchWindow struct {
	Items []struct {
		Group *struct {
			Ref  string   `json:"ref"`
			Path []string `json:"path"`
		} `json:"group"`
		Ref  string `json:"ref"`
		Name string `json:"display_name"`
	} `json:"items"`
	Next     *int   `json:"next_offset"`
	Total    *int   `json:"total"`
	More     *bool  `json:"has_more"`
	Coverage string `json:"coverage"`
}

func windowSearch(t *testing.T, h *Handler, group, options string) searchWindow {
	t.Helper()
	res := performSearch(h, "application/json", fmt.Sprintf(`{"group":%q,%s}`, group, options))
	var page searchWindow
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &page) != nil {
		t.Fatalf("expected a search page, got HTTP %d: %.180s", res.Code, res.Body.String())
	}
	return page
}

func TestDeviceWorkflowBranch(t *testing.T) {
	denied := false
	fixture := httpSearchFixture{count: 1, rows: []httpSearchRow{httpSearchDevice("desk", "agent", 8)}, override: func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/HostGroup.GetSubgroups":
			var tree struct {
				ID    int  `json:"nGroupId"`
				Depth *int `json:"nDepth"`
			}
			if json.Unmarshal(call.Body, &tree) != nil || tree.ID != 1 || tree.Depth == nil || *tree.Depth != 0 {
				t.Error("wrong tree scope")
			}
			writeHTTPResponse(t, w, sampleSubgroups)
		case "/api/v1.0/HostGroup.FindHosts":
			var q struct {
				Filter string `json:"wstrFilter"`
			}
			if json.Unmarshal(call.Body, &q) != nil {
				t.Error("invalid filter request")
			}
			switch q.Filter {
			case "(KLHST_WKS_GROUPID = 1)":
				writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
			case "(|(KLHST_WKS_GROUPID = 1)(KLHST_WKS_GROUPID = 7)(KLHST_WKS_GROUPID = 8))", "(KLHST_WKS_GROUPID = 8)":
				return false
			default:
				t.Errorf("unexpected scope %q", q.Filter)
				return false
			}
		default:
			return false
		}
		return true
	}}
	client, peer, root := newSearchHTTPTestClient(t, fixture, func(_ context.Context, i adapter.Intent) error {
		if denied && i.ResolvedGroupID != nil && *i.ResolvedGroupID == 8 {
			return errors.New("hidden group")
		}
		return nil
	})
	defer closeHTTPTestClient(t, client)
	h := newSearchHTTPTestHandler(t, client, 1<<20)
	if p := windowSearch(t, h, root.String(), `"recursive":false`); len(p.Items) != 0 || p.Coverage != "complete" {
		t.Fatal("direct members should be empty")
	}
	p := windowSearch(t, h, root.String(), `"recursive":true,"fields":["display_name","group"]`)
	if len(p.Items) != 1 || p.Items[0].Group == nil || p.Items[0].Group.Ref == "" || strings.Join(p.Items[0].Group.Path, "/") != "Branch/Desk" {
		t.Fatal("missing relative group path and reference")
	}
	child := windowSearch(t, h, p.Items[0].Group.Ref, `"limit":1`)
	if len(child.Items) != 1 || child.Items[0].Ref != p.Items[0].Ref {
		t.Fatal("child lookup changed device identity")
	}
	denied = true
	for _, req := range []string{fmt.Sprintf(`{"group":%q,"recursive":true,"count_only":true}`, root.String()), fmt.Sprintf(`{"group":%q}`, p.Items[0].Group.Ref)} {
		res := performSearch(h, "application/json", req)
		if res.Code != 404 || strings.Contains(res.Body.String(), "total") {
			t.Fatalf("unavailable group disclosed, status %d", res.Code)
		}
	}
	if n := countHTTPCalls(peer.Calls(), "/api/v1.0/HostGroup.FindHosts"); n != 3 {
		t.Fatalf("FindHosts calls = %d, want 3", n)
	}
}

func TestDeviceWorkflowWindow(t *testing.T) {
	rows := make([]httpSearchRow, 101)
	for i := range rows {
		rows[i] = httpSearchDevice(fmt.Sprintf("host-%03d", i), fmt.Sprintf("agent-%03d", i), 1)
		rows[i].display = "same"
	}
	client, peer, root := newSearchHTTPTestClient(t, httpSearchFixture{count: 101, rows: rows}, allowHTTPIntent)
	defer closeHTTPTestClient(t, client)
	h := newSearchHTTPTestHandler(t, client, 1<<20)
	first := windowSearch(t, h, root.String(), `"limit":100`)
	if first.Next == nil || *first.Next != 100 || len(first.Items) != 100 || first.Coverage != "truncated" || first.More == nil || !*first.More {
		t.Fatal("missing continuation")
	}
	last := windowSearch(t, h, root.String(), `"limit":100,"offset":100`)
	if len(last.Items) != 1 || last.Next != nil || last.More == nil || *last.More || last.Coverage != "complete" {
		t.Fatal("bad last page")
	}
	distinct := map[string]bool{}
	for _, row := range append(first.Items, last.Items...) {
		if row.Ref == "" || distinct[row.Ref] {
			t.Fatal("repeated or missing identity")
		}
		distinct[row.Ref] = true
	}
	after := windowSearch(t, h, root.String(), `"offset":102`)
	if len(after.Items) != 0 || after.Next != nil || after.Coverage != "complete" {
		t.Fatal("out of range offset")
	}
	count := windowSearch(t, h, root.String(), `"count_only":true`)
	if count.Total == nil || *count.Total != 101 || len(count.Items) != 0 || count.Coverage != "complete" {
		t.Fatal("incorrect total")
	}
	calls := peer.Calls()
	if countHTTPCalls(calls, "/api/v1.0/ChunkAccessor.GetItemsChunk") != 2 || countHTTPCalls(calls, "/api/v1.0/ChunkAccessor.Release") != 4 {
		t.Fatal("extra chunks or leaked handles")
	}
	for _, call := range calls {
		if strings.HasSuffix(call.Method, "/HostGroup.FindHosts") && !strings.Contains(string(call.Body), `"Name":"KLHST_WKS_HOSTNAME"`) {
			t.Fatal("no stable tie breaker")
		}
	}
	for _, opts := range []string{`"offset":-1`, `"offset":100000`, `"count_only":true,"offset":2`, `"count_only":true,"limit":20`} {
		res := performSearch(h, "application/json", fmt.Sprintf(`{"group":%q,%s}`, root.String(), opts))
		if res.Code != 422 {
			t.Fatalf("options %s status %d", opts, res.Code)
		}
	}
}

func TestDeviceWorkflowInvalidTree(t *testing.T) {
	for _, tree := range []string{`{"PxgRetVal":[{"type":"params","value":{"id":1,"name":"cycle"}}]}`, `{"PxgRetVal":[{"id":2}]}`, `{"PxgRetVal":[{"type":"params","value":{"id":-1,"name":"bad"}}]}`} {
		client, peer, root := newSearchHTTPTestClient(t, httpSearchFixture{override: func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
			if strings.HasSuffix(call.Method, "/HostGroup.GetSubgroups") {
				writeHTTPResponse(t, w, tree)
				return true
			}
			return false
		}}, allowHTTPIntent)
		h := newSearchHTTPTestHandler(t, client, 1<<20)
		res := performSearch(h, "application/json", fmt.Sprintf(`{"group":%q,"recursive":true}`, root.String()))
		if res.Code != 502 || countHTTPCalls(peer.Calls(), "/api/v1.0/HostGroup.FindHosts") != 0 {
			t.Fatalf("malformed group tree, HTTP %d", res.Code)
		}
		closeHTTPTestClient(t, client)
	}
}

func TestDeviceWorkflowCountBound(t *testing.T) {
	client, peer, root := newSearchHTTPTestClient(t, httpSearchFixture{count: 100001, releaseFails: true}, allowHTTPIntent)
	defer closeHTTPTestClient(t, client)
	h := newSearchHTTPTestHandler(t, client, 1<<20)
	response := performSearch(h, "application/json", fmt.Sprintf(`{"group":%q,"count_only":true}`, root.String()))
	var body struct {
		Total    *int                `json:"total"`
		Minimum  int                 `json:"minimum_total"`
		Coverage string              `json:"coverage"`
		Warnings []problemDiagnostic `json:"warnings"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &body) != nil || body.Total != nil || body.Minimum != 100001 || body.Coverage != "truncated" || len(body.Warnings) != 1 || countHTTPCalls(peer.Calls(), "/api/v1.0/ChunkAccessor.GetItemsChunk") != 0 {
		t.Fatal("unconfirmed or bounded count presented as exact")
	}
}
