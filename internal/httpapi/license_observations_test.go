package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const licenseSearch = "/v1/licenses/search"
const licenseRow = `{"type":"params","value":{"KLLIC_APP_ID":101,"KLLIC_LIMIT_DATE":{"type":"datetime","value":"2027-01-03T11:00:00Z"},"KLLIC_PROD_NAME":"Product","KLLIC_LIC_COUNT":25,"KLLIC_NHOSTS_ASCURRENT":20,"KLLIC_NHOSTS_ASNEXT":0,"KLLICSRV_KEY_INSTALLED":false,"KLLIC_LICTYPE_IS_SUBSCRIPTION":true,"KLLIC_SUBSCRINFO_ENDDATETYPE":1,"KLLIC_SERIAL":"synthetic-serial-fixture","KLLIC_CUSTOMER_INFO":"personal","KLLICSRV_KEYDATA":"never-return"}}`
const licenseHostRow = `{"KLLICSRV_HOSTNAME":"host-id-fixture","KLLICSRV_HOSTDN":"Test host","KLLICSRV_HOST_GRPID":"7","KLLICSRV_HOST_GRPNAME":"Test group","KLLICSRV_HOST_CURRENT":true,"KLLICSRV_EXPIRATION_TIME":{"type":"datetime","value":"2027-01-03T11:00:00Z"},"KLLICSRV_INSTALL_TIME":{"type":"datetime","value":"2026-12-01T10:00:00Z"},"KLLICSRV_PRODUCT":"Endpoint","KLLICSRV_VERSION":"12.4","KLLIC_LIC_IS_PENDING_SUBSCRIPTION":false}`

func licensePeer(t *testing.T, total int, rows []string) (*Handler, *kscapitest.Peer) {
	return licensePeerWithHosts(t, total, rows, nil)
}

func licensePeerWithHosts(t *testing.T, total int, rows, hostRows []string) (*Handler, *kscapitest.Peer) {
	t.Helper()
	var licenseSeen, hostSeen, acquireCalls atomic.Int32
	h, _, p, _ := operationalPeer(t, "", func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/LicenseKeys.EnumKeys":
			licenseSeen.Store(0)
			var in struct {
				Fields []string `json:"pFields"`
			}
			if json.Unmarshal(call.Body, &in) != nil || len(in.Fields) == 0 {
				t.Error("empty license projection")
			}
			serialRequested := false
			for _, f := range in.Fields {
				if f == "KLLIC_SERIAL" {
					serialRequested = true
				}
				if strings.Contains(f, "KEYDATA") || strings.Contains(f, "CUSTOMER") {
					t.Error("sensitive field requested")
				}
			}
			if !serialRequested {
				t.Error("license selector field not requested")
			}
			writeHTTPResponse(t, w, fmt.Sprintf(`{"lKeyCount":%d,"wstrIterator":"license-handle"}`, total))
		case "/api/v1.0/LicenseKeys.AcquireKeyHosts":
			acquireCalls.Add(1)
			var in struct {
				InData map[string]string `json:"pInData"`
				Fields []string          `json:"pFields"`
			}
			if json.Unmarshal(call.Body, &in) != nil || in.InData["KLLIC_SERIAL"] == "" {
				t.Error("missing single license lookup input")
			}
			for _, f := range in.Fields {
				if strings.Contains(f, "SERIAL") || strings.Contains(f, "KEYDATA") || strings.Contains(f, "CUSTOMER") {
					t.Error("sensitive host field requested")
				}
			}
			writeHTTPResponse(t, w, fmt.Sprintf(`{"lKeyCount":%d,"wstrIterator":"host-handle"}`, len(hostRows)))
		case "/api/v1.0/GroupSyncIterator.GetNextItems":
			var in struct {
				Iterator string `json:"szwIterator"`
				Count    int    `json:"nCount"`
			}
			if json.Unmarshal(call.Body, &in) != nil || in.Count < 1 {
				t.Error("invalid iterator request")
				return true
			}
			data := rows
			seen := &licenseSeen
			if in.Iterator == "host-handle" {
				data = hostRows
				seen = &hostSeen
			} else if in.Iterator != "license-handle" {
				t.Error("unknown iterator")
				return true
			}
			start := int(seen.Load())
			end := min(start+in.Count, len(data))
			if end <= start {
				writeHTTPResponse(t, w, `{"PxgRetVal":0,"bEOF":true,"pData":{"KLCSP_ITERATOR_ARRAY":[]}}`)
				return true
			}
			seen.Store(int32(end))
			eof := end == len(data) && (in.Iterator != "license-handle" || len(data) == total)
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"bEOF":%t,"pData":{"KLCSP_ITERATOR_ARRAY":[%s]}}`, end-start, eof, strings.Join(data[start:end], ",")))
		case "/api/v1.0/GroupSyncIterator.ReleaseIterator":
			if !strings.Contains(string(call.Body), `"szwIterator":"license-handle"`) && !strings.Contains(string(call.Body), `"szwIterator":"host-handle"`) {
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
		{2, []string{licenseRow, `{"KLLIC_PROD_NAME":"Other","KLLIC_SERIAL":"synthetic-other-fixture"}`}, `{"offset":1}`, 200, []string{`"items":[{"ref":"key_1_`, `"product":"Other"`, `"returned":1`}},
		{3, []string{licenseRow}, `{}`, 502, nil},
		{1, []string{`{"KLLIC_SERIAL":"synthetic-control-value"}`}, `{}`, 502, nil},
		{1, []string{`{"KLLIC_LIC_COUNT":-1}`}, `{}`, 502, nil},
	} {
		h, p := licensePeer(t, tc.total, tc.rows)
		w := workflowRequest(h, "POST", licenseSearch, tc.query)
		if w.Code != tc.status {
			t.Errorf("license status %d want %d body=%s", w.Code, tc.status, w.Body.String())
			continue
		}
		body := w.Body.String()
		for _, s := range tc.want {
			if !strings.Contains(body, s) {
				t.Errorf("license detail missing %q", s)
			}
		}
		for _, s := range []string{"synthetic-serial-fixture", "synthetic-control-value", "never-return", "personal", "license-handle", "free_count", "KLLIC_SERIAL"} {
			if strings.Contains(body, s) {
				t.Errorf("unexpected license field %q", s)
			}
		}
		if countHTTPCalls(p.Calls(), "/api/v1.0/GroupSyncIterator.ReleaseIterator") != 1 {
			t.Error("license iterator not released exactly once")
		}
	}
}

func TestLicenseObservationSelectorAndHostAssignmentView(t *testing.T) {
	h, p := licensePeerWithHosts(t, 1, []string{licenseRow}, []string{licenseHostRow})
	search := workflowRequest(h, "POST", licenseSearch, `{"limit":1}`)
	if search.Code != http.StatusOK {
		t.Fatalf("license search status %d", search.Code)
	}
	var selected struct {
		Items []struct {
			Ref string `json:"ref"`
		} `json:"items"`
	}
	if err := json.Unmarshal(search.Body.Bytes(), &selected); err != nil || len(selected.Items) != 1 || selected.Items[0].Ref == "" {
		t.Fatalf("license selector missing: %v", err)
	}
	ref := selected.Items[0].Ref
	if strings.Contains(ref, "synthetic-serial-fixture") || !strings.HasPrefix(ref, "key_1_") {
		t.Fatal("license selector exposed lookup data or has wrong type")
	}
	if selector, ok := h.client.VerifyResourceRef(ref, adapter.RefKindKey); !ok || strings.Contains(selector, "synthetic-serial-fixture") {
		t.Fatal("license selector was not signed or contains raw lookup data")
	}

	hosts := workflowRequest(h, "POST", licenseSearch, `{"view":"hosts","license_ref":"`+ref+`","limit":1}`)
	if hosts.Code != http.StatusOK {
		t.Fatalf("license host view status %d body=%s", hosts.Code, hosts.Body.String())
	}
	var page struct {
		Items []struct {
			RecordRef   string `json:"record_ref"`
			GroupRef    string `json:"group_ref"`
			Current     *bool  `json:"current"`
			DisplayName string `json:"display_name"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(hosts.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Total != 1 {
		t.Fatalf("license host page decode failed: %v", err)
	}
	if !strings.HasPrefix(page.Items[0].RecordRef, "hrec_1_") || !strings.HasPrefix(page.Items[0].GroupRef, "grp_c_1_") || page.Items[0].Current == nil || !*page.Items[0].Current || page.Items[0].DisplayName != "Test host" {
		t.Fatal("license host assignment fields were not preserved")
	}
	recordHost, recordOK := h.client.VerifyResourceRef(page.Items[0].RecordRef, adapter.RefKindHostRecord)
	_, groupOK := h.client.VerifyGroupRef(page.Items[0].GroupRef)
	if !recordOK || recordHost != "host-id-fixture" || !groupOK {
		t.Fatal("license host response refs do not resolve to their native records")
	}
	groupID, groupIDOK := h.client.ResolveGroupID(page.Items[0].GroupRef)
	if !groupIDOK || groupID != 7 {
		t.Fatal("license host group ref does not resolve to its native group")
	}
	for _, forbidden := range []string{"synthetic-serial-fixture", "never-return", "personal", "KLLIC_SERIAL", "host-handle", `"host_id"`, `"group_id"`} {
		if strings.Contains(hosts.Body.String(), forbidden) {
			t.Errorf("host response contains sensitive value %q", forbidden)
		}
	}
	if countHTTPCalls(p.Calls(), "/api/v1.0/LicenseKeys.AcquireKeyHosts") != 1 {
		t.Fatal("host view did not make exactly one selected-license lookup")
	}
	if countHTTPCalls(p.Calls(), "/api/v1.0/GroupSyncIterator.ReleaseIterator") != 3 {
		t.Fatal("search, selector-check, and host iterators were not all released")
	}
}

func TestLicenseHostViewReturnsManagedRootGroupRef(t *testing.T) {
	rootHost := strings.Replace(licenseHostRow, `"7"`, `0`, 1)
	h, _ := licensePeerWithHosts(t, 1, []string{licenseRow}, []string{rootHost})
	search := workflowRequest(h, "POST", licenseSearch, `{"limit":1}`)
	var selected struct {
		Items []struct {
			Ref string `json:"ref"`
		} `json:"items"`
	}
	if search.Code != http.StatusOK || json.Unmarshal(search.Body.Bytes(), &selected) != nil || len(selected.Items) != 1 {
		t.Fatal("could not obtain a license selector")
	}
	hosts := workflowRequest(h, "POST", licenseSearch, `{"view":"hosts","license_ref":"`+selected.Items[0].Ref+`","limit":1}`)
	if hosts.Code != http.StatusOK {
		t.Fatalf("managed root host view status %d", hosts.Code)
	}
	var response struct {
		Items []struct {
			GroupRef string `json:"group_ref"`
		} `json:"items"`
	}
	if json.Unmarshal(hosts.Body.Bytes(), &response) != nil || len(response.Items) != 1 {
		t.Fatal("managed root group ref is missing")
	}
	group, ok := h.client.VerifyGroupRef(response.Items[0].GroupRef)
	resolved, resolvedOK := h.client.ResolveGroupID(group.String())
	if !ok || !resolvedOK || group.IsChild() || resolved != 0 {
		t.Fatal("managed root group ID 0 did not produce the canonical group ref")
	}
}

func TestLicenseHostViewRejectsInvalidAndStaleSelectors(t *testing.T) {
	rows := []string{licenseRow}
	h, p := licensePeerWithHosts(t, 1, rows, []string{licenseHostRow})
	search := workflowRequest(h, "POST", licenseSearch, `{"limit":1}`)
	var selected struct {
		Items []struct {
			Ref string `json:"ref"`
		} `json:"items"`
	}
	if search.Code != http.StatusOK || json.Unmarshal(search.Body.Bytes(), &selected) != nil || len(selected.Items) != 1 {
		t.Fatal("could not obtain a license selector")
	}
	ref := selected.Items[0].Ref
	if ref == "" {
		t.Fatal("license selector is empty")
	}
	bad := workflowRequest(h, "POST", licenseSearch, `{"view":"hosts","license_ref":"invalid","limit":1}`)
	if bad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid selector status %d", bad.Code)
	}
	const prefix = "key_1_"
	encoded := strings.TrimPrefix(ref, prefix)
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(decoded) < 33 {
		t.Fatal("could not decode selector fixture")
	}
	decoded[len(decoded)-1] ^= 1
	mutated := prefix + base64.RawURLEncoding.EncodeToString(decoded)
	invalid := workflowRequest(h, "POST", licenseSearch, `{"view":"hosts","license_ref":"`+mutated+`","limit":1}`)
	if invalid.Code != http.StatusNotFound {
		t.Fatalf("tampered selector status %d", invalid.Code)
	}
	rows[0] = strings.Replace(licenseRow, "synthetic-serial-fixture", "different-fixture", 1)
	stale := workflowRequest(h, "POST", licenseSearch, `{"view":"hosts","license_ref":"`+ref+`","limit":1}`)
	if stale.Code != http.StatusNotFound {
		t.Fatalf("stale selector status %d", stale.Code)
	}
	if countHTTPCalls(p.Calls(), "/api/v1.0/LicenseKeys.AcquireKeyHosts") != 0 {
		t.Fatal("invalid or stale selector reached host acquisition")
	}
}

func TestLicenseRefRequiresExplicitHostsView(t *testing.T) {
	h, p := licensePeerWithHosts(t, 1, []string{licenseRow}, []string{licenseHostRow})
	search := workflowRequest(h, "POST", licenseSearch, `{"limit":1}`)
	var selected struct {
		Items []struct {
			Ref string `json:"ref"`
		} `json:"items"`
	}
	if search.Code != http.StatusOK || json.Unmarshal(search.Body.Bytes(), &selected) != nil || len(selected.Items) != 1 {
		t.Fatal("could not obtain a license selector")
	}
	before := countHTTPCalls(p.Calls(), "/api/v1.0/LicenseKeys.EnumKeys")
	missingView := workflowRequest(h, "POST", licenseSearch, `{"license_ref":"`+selected.Items[0].Ref+`","limit":1}`)
	if missingView.Code != http.StatusUnprocessableEntity {
		t.Fatalf("license_ref without explicit hosts view status %d", missingView.Code)
	}
	missingRef := workflowRequest(h, "POST", licenseSearch, `{"view":"hosts","limit":1}`)
	if missingRef.Code != http.StatusUnprocessableEntity {
		t.Fatalf("hosts view without license_ref status %d", missingRef.Code)
	}
	if countHTTPCalls(p.Calls(), "/api/v1.0/LicenseKeys.EnumKeys") != before || countHTTPCalls(p.Calls(), "/api/v1.0/LicenseKeys.AcquireKeyHosts") != 0 {
		t.Fatal("invalid view selection performed native work")
	}
}

func TestLicenseHostViewFailsClosedWithoutGroupScope(t *testing.T) {
	row := `{"KLLICSRV_HOSTNAME":"host-id-fixture","KLLICSRV_HOST_CURRENT":true}`
	h, p := licensePeerWithHosts(t, 1, []string{licenseRow}, []string{row})
	search := workflowRequest(h, "POST", licenseSearch, `{"limit":1}`)
	var selected struct {
		Items []struct {
			Ref string `json:"ref"`
		} `json:"items"`
	}
	if search.Code != http.StatusOK || json.Unmarshal(search.Body.Bytes(), &selected) != nil || len(selected.Items) != 1 {
		t.Fatal("could not obtain a license selector")
	}
	hosts := workflowRequest(h, "POST", licenseSearch, `{"view":"hosts","license_ref":"`+selected.Items[0].Ref+`","limit":1}`)
	if hosts.Code != http.StatusForbidden {
		t.Fatalf("missing group scope status %d body=%s", hosts.Code, hosts.Body.String())
	}
	if countHTTPCalls(p.Calls(), "/api/v1.0/GroupSyncIterator.ReleaseIterator") != 3 {
		t.Fatal("host iterator was not released after scope validation failure")
	}
}

func TestLicenseSearchFailsClosedWithoutLookupSerial(t *testing.T) {
	for _, row := range []string{`{"KLLIC_PROD_NAME":"Product"}`, `{"KLLIC_PROD_NAME":"Product","KLLIC_SERIAL":""}`} {
		h, _ := licensePeer(t, 1, []string{row})
		response := workflowRequest(h, "POST", licenseSearch, `{"limit":1}`)
		if response.Code != http.StatusBadGateway {
			t.Errorf("missing serial fixture status %d", response.Code)
		}
		if strings.Contains(response.Body.String(), "serial") {
			t.Error("error disclosed lookup field details")
		}
	}
}
