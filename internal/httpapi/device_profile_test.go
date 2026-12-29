package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const hostStateFields = "connection,unassigned,managed_by_other_server,agent_version,last_agent_connection,os,architecture,ipv4,created_at"
const hostSample = `{"KLVSRV_ID":0,"KLHST_WKS_HOSTNAME":"id1","KLHST_WKS_GROUPID":1,"KLHST_WKS_DN":"Desk","KLHST_INSTANCEID":"instance","KLHST_WKS_STATUS_ID":2,"KLHST_WKS_LAST_VISIBLE":{"type":"datetime","value":"2026-12-24T05:10:01Z"},"KLHST_WKS_STATUS":13,"KLHST_WKS_FROM_UNASSIGNED":false,"KLHST_MANAGED_OTHER_SERVER":false,"KLHST_WKS_NAG_VERSION":"17.0.0.22","KLHST_WKS_LAST_NAGENT_CONNECTED":{"type":"datetime","value":"2026-12-24T05:08:00Z"},"KLHST_WKS_OS_NAME":"Test OS","KLHST_WKS_CPU_ARCH":4,"KLHST_WKS_IP":117571776,"KLHST_WKS_CREATED":{"type":"datetime","value":"2026-10-24T05:10:00Z"}}`

func TestDeviceWorkflowProfile(t *testing.T) {
	fixture := httpSearchFixture{count: 1, override: func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			writeHTTPResponse(t, w, `{"PxgRetVal":1,"pChunk":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":`+hostSample+`}]}}`)
		case "/api/v1.0/HostGroup.GetHostInfo":
			if !strings.Contains(string(call.Body), "KLHST_WKS_NAG_VERSION") {
				t.Error("missing selected detail field")
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":`+hostSample+`}`)
		default:
			return false
		}
		return true
	}}
	client, peer, root := newSearchHTTPTestClient(t, fixture, allowHTTPIntent)
	defer closeHTTPTestClient(t, client)
	h := newSearchHTTPTestHandler(t, client, 1<<20)
	fields, err := json.Marshal(strings.Split(hostStateFields, ","))
	if err != nil {
		t.Fatal(err)
	}
	res := performSearch(h, "application/json", fmt.Sprintf(`{"group":%q,"fields":%s}`, root.String(), fields))
	var p struct {
		Items []json.RawMessage `json:"items"`
	}
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &p) != nil || len(p.Items) != 1 {
		t.Fatalf("profile search: HTTP %d", res.Code)
	}
	check := func(row []byte) string {
		t.Helper()
		var d map[string]any
		if e := json.Unmarshal(row, &d); e != nil {
			t.Fatal(e)
		}
		conn, ok := d["connection"].(map[string]any)
		if !ok || conn["visible"] != true || conn["agent_installed"] != true || conn["agent_alive"] != true || d["unassigned"] != false || d["managed_by_other_server"] != false || d["last_agent_connection"] != "2026-12-24T05:08:00Z" || d["os"] != "Test OS" || d["agent_version"] != "17.0.0.22" || d["architecture"] != "arm64" || d["ipv4"] != "192.0.2.7" || d["created_at"] != "2026-10-24T05:10:00Z" {
			t.Error("incomplete or inconsistent profile")
		}
		if d["last_seen"] != nil || d["last_sync"] != nil || d["issues"] != nil || d["display_name"] != nil {
			t.Error("unrequested or invented values")
		}
		ref, _ := d["ref"].(string)
		return ref
	}
	ref := check(p.Items[0])
	if ref == "" {
		t.Fatal("missing device reference")
	}
	path := "/v1/devices/" + ref + "?fields="
	detail := perform(h, http.MethodGet, path+hostStateFields, bearerCanary)
	if detail.Code != 200 || check(detail.Body.Bytes()) != ref {
		t.Fatalf("profile read HTTP %d", detail.Code)
	}
	for _, bad := range []string{"", "a,", "os,os", "os&fields=ipv4", "os&extra=1", "last_sync"} {
		response := perform(h, http.MethodGet, path+bad, bearerCanary)
		if response.Code != 422 {
			t.Fatalf("bad fields %q code %d", bad, response.Code)
		}
	}
	if countHTTPCalls(peer.Calls(), "/api/v1.0/HostGroup.GetHostInfo") != 1 {
		t.Error("unexpected host lookup")
	}
}

func TestDeviceWorkflowFilter(t *testing.T) {
	const combined = `"and":[{"field":"status","op":"eq","value":"warning"},{"field":"last_seen","op":"lt","value":"2026-12-24T08:10:00+03:00"}]`
	checked := 0
	client, peer, root := newSearchHTTPTestClient(t, httpSearchFixture{}, func(_ context.Context, i adapter.Intent) error {
		if i.Operation == adapter.OpSearchDevices {
			checked++
			if len(i.And) > 0 {
				if len(i.And) != 2 || i.And[0].Field != adapter.Status || i.And[1].Field != adapter.LastSeen {
					t.Error("wrong policy scope")
				}
				i.And[0].Value = "critical"
			}
		}
		return nil
	})
	defer closeHTTPTestClient(t, client)
	h := newSearchHTTPTestHandler(t, client, 1<<20)
	cases := []struct{ opt, expected string }{
		{combined, `(&(KLHST_WKS_GROUPID = 1)(KLHST_WKS_STATUS_ID = 2)(KLHST_WKS_LAST_VISIBLE < T"2026-12-24 05:10:00"))`},
		{`"filter":{"field":"fqdn","op":"eq","value":"a\"b"}`, `(&(KLHST_WKS_GROUPID = 1)(KLHST_WKS_FQDN = "a""b"))`},
		{`"filter":{"field":"ipv4","op":"eq","value":"192.0.2.7"}`, `(&(KLHST_WKS_GROUPID = 1)(KLHST_WKS_IP = 117571776))`},
		{`"filter":{"field":"os","op":"eq","value":"Linux"}`, `(&(KLHST_WKS_GROUPID = 1)(KLHST_WKS_OS_NAME = "Linux"))`},
		{`"filter":{"field":"agent_version","op":"eq","value":"17.1"}`, `(&(KLHST_WKS_GROUPID = 1)(KLHST_WKS_NAG_VERSION = "17.1"))`},
	}
	for _, tc := range cases {
		p := windowSearch(t, h, root.String(), tc.opt+`,"count_only":true`)
		if p.Total == nil || *p.Total != 0 {
			t.Fatal("empty filtered count missing")
		}
		var f struct {
			Filter string `json:"wstrFilter"`
		}
		for _, call := range peer.Calls() {
			if strings.HasSuffix(call.Method, "/HostGroup.FindHosts") {
				if err := json.Unmarshal(call.Body, &f); err != nil {
					t.Fatal(err)
				}
			}
		}
		if f.Filter != tc.expected {
			t.Errorf("filter %s, expected %s", f.Filter, tc.expected)
		}
	}
	if checked != len(cases)*2 {
		t.Fatal("policy calls")
	}
	before := len(peer.Calls())
	for _, opt := range []string{`"and":[]`, `"filter":{"field":"last_seen","op":"lt","value":"2026-02-01T04:05:06+24:00"}`, combined + `,"filter":{"field":"status","op":"eq","value":"critical"}`, `"and":[{"field":"status","op":"eq","value":"warning"},{"field":"status","op":"eq","value":"critical"}]`, `"filter":{"field":"status","op":"eq","value":"unknown"}`, `"filter":{"field":"last_seen","op":"lt","value":"2026-12-24"}`, `"filter":{"field":"last_seen","op":"lt","value":"2026-12-24T00:00:00.1Z"}`, `"filter":{"field":"ipv4","op":"eq","value":"::1"}`, `"filter":{"field":"os","op":"eq","value":"*"}`, `"filter":{"field":"agent_version","op":"lt","value":"17"}`} {
		response := performSearch(h, "application/json", fmt.Sprintf(`{"group":%q,%s}`, root.String(), opt))
		if response.Code != 422 {
			t.Errorf("invalid filter %s code %d", opt, response.Code)
		}
	}
	if len(peer.Calls()) != before {
		t.Fatal("rejected filters contacted server")
	}
}

func TestDeviceWorkflowFieldAbsence(t *testing.T) {
	client, _, root := newSearchHTTPTestClient(t, httpSearchFixture{count: 1, rows: []httpSearchRow{httpSearchDevice("desk", "", 1)}}, allowHTTPIntent)
	defer closeHTTPTestClient(t, client)
	h := newSearchHTTPTestHandler(t, client, 1<<20)
	res := performSearch(h, "application/json", fmt.Sprintf(`{"group":%q,"fields":["last_seen","last_agent_connection","connection","agent_version"]}`, root.String()))
	var p struct{ Items []map[string]json.RawMessage }
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &p) != nil || len(p.Items) != 1 {
		t.Fatalf("profile search HTTP %d", res.Code)
	}
	row := p.Items[0]
	if row["last_seen"] == nil || row["last_agent_connection"] != nil || row["connection"] != nil || row["ref"] != nil || strings.Count(string(row["issues"]), `"unknown"`) != 3 {
		t.Fatal("absence presented as a fact")
	}
}
