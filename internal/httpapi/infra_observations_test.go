package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const samplePoint = `{"type":"params","value":{"UaHostId":"point-1","UaHostDisplayName":"Branch","UaIsCg":false,"UaDistributePackages":true}}`

func infraPeer(t *testing.T) (*Handler, *adapter.Client, *kscapitest.Peer, string) {
	t.Helper()
	return operationalPeer(t, "", func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/ServerHierarchy.GetServerInfo":
			for _, token := range []string{`"lServer":13`, "pFields", "KLSRVH_SRV_GROUPID", "KLSRVH_SRV_VERSION", "KLSRVH_SRV_STATUS", "KLSRVH_SRV_LAST_CONNECTED", "KLSRVH_SRV_PASSIVE"} {
				if !strings.Contains(string(call.Body), token) {
					t.Errorf("server detail missing %q", token)
				}
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLSRVH_SRV_ID":13,"KLSRVH_SRV_DN":"Office","KLSRVH_SRV_GROUPID":0,"KLSRVH_SRV_STATUS":1,"KLSRVH_SRV_VERSION":"17.0","KLSRVH_SRV_LAST_CONNECTED":{"type":"datetime","value":"2026-01-03T11:00:00Z"}}}}`)
		case "/api/v1.0/UaControl.GetUpdateAgentsList":
			writeHTTPResponse(t, w, `{"pUasArr":[`+samplePoint+`]}`)
		case "/api/v1.0/UaControl.GetUpdateAgentsDisplayInfoForHost":
			if !strings.Contains(string(call.Body), `"wstrHostId":"host-a"`) {
				t.Error("wrong display scope")
			}
			writeHTTPResponse(t, w, `{"pUaInfo":[`+samplePoint+`]}`)
		case "/api/v1.0/UaControl.GetUpdateAgentInfo":
			if !strings.Contains(string(call.Body), `"wstrUaHostId":"point-1"`) {
				t.Error("point scope mismatch")
			}
			writeHTTPResponse(t, w, `{"pUaInfo":`+samplePoint+`}`)
		default:
			return false
		}
		return true
	})
}

func TestOperationalReadsDistribution(t *testing.T) {
	h, c, p, d := infraPeer(t)
	dev := strings.TrimPrefix(d, "/v1/devices/")
	var old string
	for _, url := range []string{"/v1/update-agents", "/v1/update-agents/host/" + dev + "/display-info"} {
		response := perform(h, "GET", url, bearerCanary)
		var result struct {
			Items []struct {
				Ref     string `json:"record_ref"`
				Gateway *bool  `json:"UaIsCg"`
			}
		}
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil || len(result.Items) != 1 || result.Items[0].Ref == "" {
			t.Fatalf("point reference missing, HTTP %d", response.Code)
		}
		item := result.Items[0]
		if old != "" && old != item.Ref || item.Gateway == nil || *item.Gateway {
			t.Error("wrong assignment or missing gateway flag")
		}
		old = item.Ref
	}
	r := perform(h, "GET", "/v1/update-agents/"+old+"/info", bearerCanary)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"UaDistributePackages":true`) {
		t.Fatal("missing point detail")
	}
	if n := countHTTPCalls(p.Calls(), "/api/v1.0/HostGroup.GetHostInfo"); n != 1 {
		t.Errorf("device checks %d", n)
	}
	roots, e := c.Groups().Roots(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	body := fmt.Sprintf(`{"group":"%s","record_ref":"%s","count_only":true}`, roots.Items[0].Ref, old)
	w := workflowRequest(h, "POST", "/v1/devices/search", body)
	if w.Code != 200 {
		t.Errorf("cannot scope search to a host record, HTTP %d", w.Code)
	}
	for _, call := range p.Calls() {
		if strings.HasSuffix(call.Method, "FindHosts") && (!strings.Contains(string(call.Body), "KLHST_WKS_HOSTNAME") || !strings.Contains(string(call.Body), "point-1")) {
			t.Error("missing record constraint")
		}
	}
	for _, url := range []string{"/v1/update-agents/" + old + "/info?ua_host_id=elsewhere", "/v1/update-agents/host/" + dev + "/display-info?host_id=elsewhere", "/v1/update-agents/hrec_1_invalid/info", "/v1/update-agents/host/dev_1_invalid/display-info"} {
		if r := perform(h, "GET", url, bearerCanary); r.Code < 400 || r.Code >= 500 {
			t.Errorf("unexpected point response %d", r.Code)
		}
	}
}

func TestOperationalReadsServerDetail(t *testing.T) {
	h, c, _, _ := infraPeer(t)
	ref, err := c.EncodeIntResourceRef(adapter.RefKindServer, 13)
	if err != nil {
		t.Fatal(err)
	}
	w := perform(h, "GET", "/v1/topology/servers/"+ref.String(), bearerCanary)
	_, etag, err := h.resolveServerETag(t.Context(), 13)
	if w.Code != 200 || err != nil || w.Header().Get("ETag") == "" || w.Header().Get("ETag") != etag.HeaderValue() {
		t.Errorf("detail and precondition disagree HTTP %d", w.Code)
	}
}

func TestOperationalReadsExplicitScope(t *testing.T) {
	h, _, _, _ := operationalPeer(t, "", func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/LicensePolicy.IsLimitedMode", "/api/v1.0/LicensePolicy.GetTotalLicenseCount", "/api/v1.0/LicensePolicy.GetFreeLicenseCount":
			if !strings.Contains(string(call.Body), `"nFunctionality":4`) {
				t.Error("wrong license scope")
			}
			if strings.HasSuffix(call.Method, "LimitedMode") {
				writeHTTPResponse(t, w, `{"PxgRetVal":false}`)
			} else {
				writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
			}
		case "/api/v1.0/ServerHierarchy.GetChildServers", "/api/v1.0/VServers.GetVServers":
			if !strings.Contains(string(call.Body), ":-1") {
				t.Error("server listing limited to one group")
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":[]}`)
		default:
			return false
		}
		return true
	})
	for _, path := range []string{"licenses/limited-mode?functionality=4", "licenses/total-count?functionality=4", "licenses/free-count?functionality=4", "topology/servers?group_id=-1", "topology/vservers?parent_group_id=-1"} {
		url := "/v1/" + path
		if w := perform(h, "GET", url, bearerCanary); w.Code != 200 {
			t.Errorf("%s HTTP %d", path, w.Code)
		}
		root, val, _ := strings.Cut(url, "=")
		for _, invalid := range []string{root + "=", root + "=abc", root + "=-2", root + "=2147483648", url + "&extra=1", url + "&" + strings.Split(path, "?")[1]} {
			if w := perform(h, "GET", invalid, bearerCanary); w.Code != 422 {
				t.Errorf("unexpected invalid query HTTP %d for value %s", w.Code, val)
			}
		}
	}
	if w := perform(h, "GET", "/v1/licenses/limited-mode?functionality=3", bearerCanary); w.Code != 422 {
		t.Errorf("unknown functionality HTTP %d", w.Code)
	}
}
