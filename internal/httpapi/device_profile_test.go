package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const hostStateFields = "connection,unassigned,managed_by_other_server,agent_version,last_agent_connection,os,os_version,info_updated_at,architecture,ipv4,created_at"
const hostSample = `{"KLVSRV_ID":0,"KLHST_WKS_HOSTNAME":"id1","KLHST_WKS_GROUPID":1,"KLHST_WKS_DN":"Desk","KLHST_INSTANCEID":"instance","KLHST_WKS_STATUS_ID":2,"KLHST_WKS_LAST_VISIBLE":{"type":"datetime","value":"2026-12-24T05:10:01Z"},"KLHST_WKS_STATUS":13,"KLHST_WKS_FROM_UNASSIGNED":false,"KLHST_MANAGED_OTHER_SERVER":false,"KLHST_WKS_NAG_VERSION":"17.0.0.22","KLHST_WKS_LAST_NAGENT_CONNECTED":{"type":"datetime","value":"2026-12-24T05:08:00Z"},"KLHST_WKS_PTYPE":6,"KLHST_WKS_OS_NAME":"Linux","KLHST_WKS_OS_VER_MAJOR":1795,"KLHST_WKS_OS_VER_MINOR":1792,"KLHST_WKS_LAST_INFOUDATE":{"type":"datetime","value":"2026-12-24T05:09:59Z"},"KLHST_WKS_CPU_ARCH":4,"KLHST_WKS_IP":117571776,"KLHST_WKS_CREATED":{"type":"datetime","value":"2026-10-24T05:10:00Z"}}`

func TestDeviceWorkflowProfile(t *testing.T) {
	fixture := httpSearchFixture{count: 1, override: func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			writeHTTPResponse(t, w, `{"PxgRetVal":1,"pChunk":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":`+hostSample+`}]}}`)
		case "/api/v1.0/HostGroup.GetHostInfo":
			if strings.Contains(string(call.Body), "KLHST_WKS_OS_VER_MAJOR") {
				for _, field := range []string{"KLHST_WKS_NAG_VERSION", "KLHST_WKS_PTYPE", "KLHST_WKS_OS_VER_MINOR", "KLHST_WKS_OS_BUILD_NUMBER", "KLHST_WKS_LAST_INFOUDATE"} {
					if !strings.Contains(string(call.Body), field) {
						t.Errorf("missing selected detail field %q", field)
					}
				}
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":`+hostSample+`}`)
		case "/api/v1.0/HostGroup.FindHosts":
			var request struct {
				Fields []string `json:"vecFieldsToReturn"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode FindHosts fields: %v", err)
				return true
			}
			if slices.Contains(request.Fields, "KLHST_WKS_OS_VER_MAJOR") {
				for _, field := range []string{"KLHST_WKS_PTYPE", "KLHST_WKS_OS_VER_MINOR", "KLHST_WKS_OS_BUILD_NUMBER", "KLHST_WKS_LAST_INFOUDATE"} {
					if !slices.Contains(request.Fields, field) {
						t.Errorf("missing selected search field %q", field)
					}
				}
			} else if slices.Contains(request.Fields, "KLHST_WKS_OS_VER_MINOR") || slices.Contains(request.Fields, "KLHST_WKS_OS_BUILD_NUMBER") || slices.Contains(request.Fields, "KLHST_WKS_LAST_INFOUDATE") || slices.Contains(request.Fields, "KLHST_WKS_PTYPE") {
				t.Error("default search requested optional OS metadata")
			}
			return false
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
		t.Logf("native calls: %+v", peer.Calls())
		t.Fatalf("profile search: HTTP %d: %s", res.Code, res.Body.String())
	}
	check := func(row []byte) string {
		t.Helper()
		var d map[string]any
		if e := json.Unmarshal(row, &d); e != nil {
			t.Fatal(e)
		}
		conn, ok := d["connection"].(map[string]any)
		if !ok || conn["visible"] != true || conn["agent_installed"] != true || conn["agent_alive"] != true || d["unassigned"] != false || d["managed_by_other_server"] != false || d["last_agent_connection"] != "2026-12-24T05:08:00Z" || d["os"] != "Linux" || d["os_version"] != "Linux kernel 7.3.7.0" || d["info_updated_at"] != "2026-12-24T05:09:59Z" || d["agent_version"] != "17.0.0.22" || d["architecture"] != "arm64" || d["ipv4"] != "192.0.2.7" || d["created_at"] != "2026-10-24T05:10:00Z" {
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
	defaultDetail := perform(h, http.MethodGet, "/v1/devices/"+ref, bearerCanary)
	if defaultDetail.Code != 200 {
		t.Fatalf("default device lookup HTTP %d", defaultDetail.Code)
	}
	var defaultDevice map[string]any
	if err := json.Unmarshal(defaultDetail.Body.Bytes(), &defaultDevice); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"os", "os_version", "info_updated_at", "architecture", "ipv4", "created_at", "connection"} {
		if _, ok := defaultDevice[field]; ok {
			t.Errorf("default device projection included optional field %q", field)
		}
	}
	for _, field := range []string{"display_name", "status", "last_seen"} {
		if _, ok := defaultDevice[field]; !ok {
			t.Errorf("default device projection dropped field %q", field)
		}
	}
	defaultPage := performSearch(h, "application/json", fmt.Sprintf(`{"group":%q,"limit":1}`, root.String()))
	if defaultPage.Code != 200 {
		t.Fatalf("default search HTTP %d", defaultPage.Code)
	}
	var defaultBody struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(defaultPage.Body.Bytes(), &defaultBody); err != nil || len(defaultBody.Items) != 1 {
		t.Fatalf("decode default search: %v", err)
	}
	for _, field := range []string{"os", "os_version", "info_updated_at", "architecture", "ipv4", "created_at", "connection"} {
		if _, ok := defaultBody.Items[0][field]; ok {
			t.Errorf("default projection included optional field %q", field)
		}
	}
	for _, field := range []string{"display_name", "status", "last_seen"} {
		if _, ok := defaultBody.Items[0][field]; !ok {
			t.Errorf("default projection dropped field %q", field)
		}
	}
	rawIssues, ok := defaultBody.Items[0]["issues"]
	if !ok {
		t.Fatal("default projection did not report the missing FQDN")
	}
	encodedIssues, err := json.Marshal(rawIssues)
	if err != nil {
		t.Fatal(err)
	}
	var issues []map[string]string
	if err := json.Unmarshal(encodedIssues, &issues); err != nil {
		t.Fatalf("decode default issues: %v", err)
	}
	if len(issues) != 1 || issues[0]["field"] != "fqdn" || issues[0]["reason"] != "unknown" {
		t.Fatalf("default field issues = %v", issues)
	}
	for _, bad := range []string{"", "a,", "os,os", "os&fields=ipv4", "os&extra=1", "last_sync"} {
		response := perform(h, http.MethodGet, path+bad, bearerCanary)
		if response.Code != 422 {
			t.Fatalf("bad fields %q code %d", bad, response.Code)
		}
	}
	if countHTTPCalls(peer.Calls(), "/api/v1.0/HostGroup.GetHostInfo") != 2 {
		t.Error("expected one selected and one default host lookup")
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
