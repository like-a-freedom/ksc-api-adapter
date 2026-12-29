package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func queryRequest(t *testing.T, c *adapter.Client) string {
	t.Helper()
	roots, e := c.Groups().Roots(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	ref, e := c.EncodeIntResourceRef(adapter.RefKindQuery, 11)
	if e != nil {
		t.Fatal(e)
	}
	return fmt.Sprintf(`{"group":"%s","selection_ref":"%s","count_only":true,"filter":{"field":"display_name","op":"eq","value":"Desk"}}`, roots.Items[0].Ref, ref)
}

func TestOperationalReadsSelection(t *testing.T) {
	h, c, p, _ := operationalPeer(t, "", nil)
	input := queryRequest(t, c)
	for range 2 {
		w := workflowRequest(h, "POST", "/v1/devices/search", input)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"total":2`) {
			t.Fatalf("saved selection HTTP %d", w.Code)
		}
	}
	if countHTTPCalls(p.Calls(), "/api/v1.0/QueriesStorage.GetQuery") != 2 || countHTTPCalls(p.Calls(), "/api/v1.0/HostGroup.FindHosts") != 2 {
		t.Error("membership or definition cached across requests")
	}
	for _, call := range p.Calls() {
		if !strings.HasSuffix(call.Method, "FindHosts") {
			continue
		}
		var input struct {
			Filter string `json:"wstrFilter"`
		}
		if err := json.Unmarshal(call.Body, &input); err != nil {
			t.Fatal(err)
		}
		for _, token := range []string{"(&", "KLHST_WKS_GROUPID", "KLHST_WKS_STATUS_ID=2", "Desk"} {
			if !strings.Contains(input.Filter, token) {
				t.Errorf("missing condition %s", token)
			}
		}
	}
}

func TestOperationalReadsSelectionInvalid(t *testing.T) {
	for _, tc := range []struct {
		kind   int
		filter string
		want   int
	}{
		{2, "(event_type=123)", 422}, {1, "", 422}, {1, "  ", 422}, {1, "(a=1))(b=2)", 422}, {1, `(a="bad)`, 422},
	} {
		h, c, p, _ := operationalPeer(t, "", func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
			if !strings.HasSuffix(call.Method, "GetQuery") {
				return false
			}
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"KLQRS_QUERY_TYPE":%d,"KLQRS_QUERY_GUID":"guid-1","KLQRS_QUERY_DATA":{"type":"params","value":{"Name":"Lab","Query":%q}}}}`, tc.kind, tc.filter))
			return true
		})
		input := queryRequest(t, c)
		r := workflowRequest(h, "POST", "/v1/devices/search", input)
		if r.Code != tc.want || countHTTPCalls(p.Calls(), "/api/v1.0/HostGroup.FindHosts") != 0 {
			t.Errorf("invalid selection HTTP %d, want %d without a host search", r.Code, tc.want)
		}
	}
}

func TestOperationalReadsSelectionChange(t *testing.T) {
	var calls atomic.Int32
	h, c, p, _ := operationalPeer(t, "", func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		if !strings.HasSuffix(call.Method, "GetQuery") {
			return false
		}
		expr := `(KLHST_WKS_DN="Sample (""A"")")`
		if calls.Add(1) > 1 {
			expr = ` (KLHST_WKS_CREATED>=CURTIME(-86400))`
		}
		writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"KLQRS_QUERY_TYPE":1,"KLQRS_QUERY_GUID":"guid-1","KLQRS_QUERY_DATA":{"type":"params","value":{"Name":"Lab","Query":%q}}}}`, expr))
		return true
	})
	body := queryRequest(t, c)
	for range 2 {
		if r := workflowRequest(h, "POST", "/v1/devices/search", body); r.Code != 200 {
			t.Fatalf("saved query status %d", r.Code)
		}
	}
	var seen []string
	for _, req := range p.Calls() {
		if strings.HasSuffix(req.Method, "FindHosts") {
			seen = append(seen, string(req.Body))
		}
	}
	if len(seen) != 2 || !strings.Contains(seen[0], "Sample") || strings.Contains(seen[1], "Sample") || !strings.Contains(seen[1], "CURTIME") {
		t.Error("membership did not use the refreshed expression")
	}
}
