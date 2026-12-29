package httpapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func workflowRequest(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+bearerCanary)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestReferencedLists(t *testing.T) {
	const policy = `{"type":"params","value":{"KLPOL_ID":42,"KLPOL_DN":"Main Policy","KLPOL_ACTIVE":true}}`
	const query = `{"type":"params","value":{"KLQRS_QUERY_ID":11,"KLQRS_QUERY_GUID":"d3a9","KLQRS_QUERY_DATA":{"type":"params","value":{"Name":"Lab"}}}}`
	client, _ := newHTTPTestClient(t, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/Policy.GetPoliciesForGroup", "/api/v1.0/Policy.GetEffectivePoliciesForGroup":
			writeHTTPResponse(t, w, `{"PxgRetVal":[`+policy+`]}`)
		case "/api/v1.0/Policy.GetPolicyData":
			writeHTTPResponse(t, w, `{"PxgRetVal":`+policy+`}`)
		case "/api/v1.0/QueriesStorage.GetQueries":
			writeHTTPResponse(t, w, `{"PxgRetVal":[`+query+`]}`)
		case "/api/v1.0/QueriesStorage.GetQuery":
			if !strings.Contains(string(call.Body), `"nId":11`) {
				t.Error("wrong query ID")
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLQRS_QUERY_TYPE":1,"KLQRS_QUERY_GUID":"d3a9","KLQRS_QUERY_DATA":{"type":"params","value":{"Name":"Lab"}}}}`)
		case "/api/v1.0/PackagesApi.GetPackages", "/api/v1.0/PackagesApi.GetPackages2":
			writeHTTPResponse(t, w, `{"PxgRetVal":[{"type":"params","value":{"KLPKG_NPI_PKGID":19,"KLPKG_NPI_NAME":"Lab"}}]}`)
		case "/api/v1.0/PackagesApi.GetPackageInfo":
			if !strings.Contains(string(call.Body), `"nPackageId":19`) {
				t.Error("wrong package ID")
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLPKG_NPI_PKGID":19}}}`)
		case "/api/v1.0/ServerHierarchy.GetChildServers":
			writeHTTPResponse(t, w, `{"PxgRetVal":[{"type":"params","value":{"KLSRVH_SRV_ID":13}}]}`)
		case "/api/v1.0/VServers.GetVServers":
			writeHTTPResponse(t, w, `{"PxgRetVal":[{"KLVSRV_ID":17}]}`)
		case "/api/v1.0/ServerHierarchy.GetServerInfo", "/api/v1.0/VServers.GetVServerInfo":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"name":"Office"}}}`)
		case "/api/v1.0/Tasks.ResolveTaskId":
			writeHTTPResponse(t, w, `{"PxgRetVal":"task-1"}`)
		case "/api/v1.0/Tasks.GetTaskGroup":
			writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/Tasks.GetTask":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"TASK_UNIQUE_ID":"task-1","DisplayName":"Deploy"}}}`)
		default:
			return false
		}
		return true
	})
	defer closeHTTPTestClient(t, client)
	h := newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2)
	roots, err := client.Groups().Roots(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	group := "/v1/groups/" + roots.Items[0].Ref.String()
	for _, tc := range []struct{ name, path, detail, marker, body string }{
		{"query", "/v1/queries/by-type?type=1", "/v1/queries/", `"ID":11`, ""},
		{"direct policy", group + "/policies", "/v1/policies/", `"ID":42`, ""},
		{"effective policy", group + "/policies/effective", "/v1/policies/", `"ID":42`, ""},
		{"package", "/v1/packages", "/v1/packages/", `"KLPKG_NPI_PKGID":19`, ""},
		{"package v2", "/v1/packages/v2", "/v1/packages/", `"KLPKG_NPI_PKGID":19`, ""},
		{"child server", "/v1/topology/servers", "/v1/topology/servers/", `"KLSRVH_SRV_ID":13`, ""},
		{"virtual server", "/v1/topology/vservers", "/v1/topology/vservers/", `"KLVSRV_ID":17`, ""},
		{"resolved task", "/v1/tasks/resolve", "/v1/tasks/", `"task_id":"task-1"`, `{"prts_task_id":"109"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			method := http.MethodGet
			if tc.body != "" {
				method = http.MethodPost
			}
			w := workflowRequest(h, method, tc.path, tc.body)
			if w.Code != 200 || !strings.Contains(w.Body.String(), tc.marker) {
				t.Fatalf("missing original data: %d %s", w.Code, w.Body)
			}
			var page struct {
				Items []struct {
					Ref string `json:"ref"`
				} `json:"items"`
				Ref string `json:"ref"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
			ref := page.Ref
			if len(page.Items) == 1 {
				ref = page.Items[0].Ref
			}
			if ref == "" {
				t.Fatal("no reference to open the existing resource")
			}
			detail := perform(h, http.MethodGet, tc.detail+ref, bearerCanary)
			if detail.Code != 200 {
				t.Fatalf("cannot follow reference: %d %s", detail.Code, detail.Body)
			}
			assertProblem(t, perform(h, http.MethodGet, tc.detail+"11", bearerCanary), 404)
		})
	}
}

func TestReferencedListsForDevice(t *testing.T) {
	client, peer := newHTTPTestClient(t, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/HostGroup.GetHostInfo":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"managed-host","KLHST_INSTANCEID":"inst-1","KLHST_WKS_GROUPID":0,"KLVSRV_ID":0}}`)
		case "/api/v1.0/Tasks.GetAllTasksOfHost":
			writeHTTPResponse(t, w, `{"PxgRetVal":["task-1","task-2"]}`)
		default:
			return false
		}
		return true
	})
	defer closeHTTPTestClient(t, client)
	h := newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2)
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	get := func(inst string) *httptest.ResponseRecorder {
		ref := makeSignedTestDeviceRef(t, key, "http-test-generation", "managed-host", inst)
		return perform(h, http.MethodGet, "/v1/devices/"+ref.String()+"/tasks", bearerCanary)
	}
	w := get("inst-1")
	var page struct {
		Items []string `json:"items"`
		Refs  []string `json:"refs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || len(page.Items) != 2 || len(page.Refs) != 2 {
		t.Errorf("want two task IDs with matching refs, got status %d, items %d, refs %d", w.Code, len(page.Items), len(page.Refs))
	} else {
		for i, ref := range page.Refs {
			id, ok := client.VerifyResourceRef(ref, adapter.RefKindTask)
			if !ok || id != page.Items[i] {
				t.Error("task reference order or type mismatch")
			}
		}
	}
	assertProblem(t, get("replaced"), 404)
	if got := countHTTPCalls(peer.Calls(), "/api/v1.0/Tasks.GetAllTasksOfHost"); got != 1 {
		t.Errorf("sent %d task requests, want one", got)
	}
}

func TestStoredQueryType(t *testing.T) {
	client, peer := newHTTPTestClient(t, nil)
	defer closeHTTPTestClient(t, client)
	h := newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2)
	for _, arg := range []string{"", "type=1&type=2", "type=1&junk=b", "type=1&bad=%xx", "type=-1", "type=3", "type=999999999999999999999"} {
		t.Run(arg, func(t *testing.T) {
			assertProblem(t, perform(h, http.MethodGet, "/v1/queries/by-type?"+arg, bearerCanary), 422)
		})
	}
	if len(peer.Calls()) != 0 {
		t.Error("invalid query reached KSC")
	}
}
