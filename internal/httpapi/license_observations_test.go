package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const licenseSearch = "/v1/licenses/search"
const licenseRow = `{"type":"params","value":{"KLLIC_APP_ID":101,"KLLIC_LIMIT_DATE":{"type":"datetime","value":"2027-01-03T11:00:00Z"},"KLLIC_PROD_NAME":"Product","KLLIC_LIC_COUNT":25,"KLLIC_NHOSTS_ASCURRENT":20,"KLLIC_NHOSTS_ASNEXT":0,"KLLICSRV_KEY_INSTALLED":false,"KLLIC_LICTYPE_IS_SUBSCRIPTION":true,"KLLIC_SUBSCRINFO_ENDDATETYPE":1,"KLLIC_SERIAL":"sensitive-id","KLLIC_CUSTOMER_INFO":"personal","KLLICSRV_KEYDATA":"never-return"}}`

func licensePeer(t *testing.T, total int, rows []string) (*Handler, *kscapitest.Peer) {
	t.Helper()
	var seen atomic.Int32
	h, _, p, _ := operationalPeer(t, "", func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/LicenseKeys.EnumKeys":
			var in struct {
				Fields []string `json:"pFields"`
			}
			if json.Unmarshal(call.Body, &in) != nil || len(in.Fields) == 0 {
				t.Error("empty license projection")
			}
			for _, f := range in.Fields {
				if strings.Contains(f, "SERIAL") || strings.Contains(f, "KEYDATA") || strings.Contains(f, "CUSTOMER") {
					t.Error("sensitive field requested")
				}
			}
			writeHTTPResponse(t, w, fmt.Sprintf(`{"lKeyCount":%d,"wstrIterator":"license-handle"}`, total))
		case "/api/v1.0/GroupSyncIterator.GetNextItems":
			i := int(seen.Add(1)) - 1
			if i >= len(rows) {
				writeHTTPResponse(t, w, `{"PxgRetVal":0,"bEOF":true,"pData":{"KLCSP_ITERATOR_ARRAY":[]}}`)
				return true
			}
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":1,"bEOF":%t,"pData":{"KLCSP_ITERATOR_ARRAY":[%s]}}`, i+1 == total, rows[i]))
		case "/api/v1.0/GroupSyncIterator.ReleaseIterator":
			if !strings.Contains(string(call.Body), `"szwIterator":"license-handle"`) {
				t.Error("release handle mismatch")
			}
			writeHTTPResponse(t, w, `{}`)
		default:
			return false
		}
		return true
	})
	return h, p
}

func TestOperationalReadsLicenses(t *testing.T) {
	for _, tc := range []struct {
		total  int
		rows   []string
		query  string
		status int
		want   []string
	}{
		{0, nil, `{}`, 200, []string{`"items":[]`, `"total":0`}},
		{2, []string{licenseRow}, `{"limit":1}`, 200, []string{`"current_hosts":20`, `"next_hosts":0`, `"capacity":25`, `"installed_on_server":false`, `"next_offset":1`, `"subscription":true`, `"limit_date":"2027-01-03T11:00:00Z"`}},
		{2, []string{licenseRow, `{"KLLIC_PROD_NAME":"Other"}`}, `{"offset":1}`, 200, []string{`"items":[{"product":"Other"}]`, `"returned":1`}},
		{3, []string{licenseRow}, `{}`, 502, nil},
		{1, []string{`{"KLLIC_SERIAL":"sensitive-id"}`}, `{}`, 502, nil},
		{1, []string{`{"KLLIC_LIC_COUNT":-1}`}, `{}`, 502, nil},
	} {
		h, p := licensePeer(t, tc.total, tc.rows)
		w := workflowRequest(h, "POST", licenseSearch, tc.query)
		if w.Code != tc.status {
			t.Errorf("license status %d want %d", w.Code, tc.status)
			continue
		}
		body := w.Body.String()
		for _, s := range tc.want {
			if !strings.Contains(body, s) {
				t.Errorf("license detail missing %q", s)
			}
		}
		for _, s := range []string{"sensitive-id", "never-return", "personal", "license-handle", "free_count", "KLLIC_SERIAL"} {
			if strings.Contains(body, s) {
				t.Errorf("unexpected license field %q", s)
			}
		}
		if countHTTPCalls(p.Calls(), "/api/v1.0/GroupSyncIterator.ReleaseIterator") != 1 {
			t.Error("license iterator not released exactly once")
		}
	}
}
