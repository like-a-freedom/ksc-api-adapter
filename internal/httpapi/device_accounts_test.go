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

const accountSearchPath = "/v1/device-users/search"
const testDeviceAccount = `{"ul_binId":{"type":"binary","value":"AAECAwQFBgcICQoLDA0ODw=="},"ul_nVServer":0,"ul_bUser":true,"ul_wstrSamAccountName":"j.doe","ul_wstrDisplayName":"J Doe","ul_wstrDomainSAM":"SALES","ul_wstrMail":"never-return"}`

func accountObserver(t *testing.T, row string) (*Handler, *adapter.Client, *kscapitest.Peer) {
	t.Helper()
	h, c, p, _ := operationalPeer(t, "", func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/SrvView.ResetIterator":
			for _, token := range []string{"ul_bUser", "ul_nVServer", "ul_wstrSamAccountName", "ul_wstrPrincipalName", "j.doe", "SALES"} {
				if !strings.Contains(string(call.Body), token) {
					t.Errorf("missing selector %s", token)
				}
			}
			writeHTTPResponse(t, w, `{"wstrIteratorId":"user-lookup"}`)
		case "/api/v1.0/SrvView.GetRecordRange":
			writeHTTPResponse(t, w, `{"pRecords":{"KLCSP_ITERATOR_ARRAY":[`+row+`]}}`)
		default:
			return false
		}
		return true
	})
	return h, c, p
}

func TestOperationalReadsDeviceAccount(t *testing.T) {
	h, c, p := accountObserver(t, testDeviceAccount)
	w := workflowRequest(h, "POST", accountSearchPath, `{"login":"j.doe","domain":"SALES"}`)
	var page struct {
		Items []struct{ Ref, Login, Name, Domain string }
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].Ref == "" || page.Items[0].Domain != "SALES" || page.Items[0].Login != "j.doe" || strings.Contains(w.Body.String(), "never-return") {
		t.Fatalf("invalid account page HTTP %d", w.Code)
	}
	roots, err := c.Groups().Roots(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, relation := range []string{"owner", "open_session", "unknown", ""} {
		input := fmt.Sprintf(`{"group":"%s","user":{"ref":"%s","relation":"%s"},"count_only":true}`, roots.Items[0].Ref, page.Items[0].Ref, relation)
		response := workflowRequest(h, "POST", "/v1/devices/search", input)
		expected := 200
		if relation == "unknown" || relation == "" {
			expected = 422
		}
		if response.Code != expected {
			t.Errorf("%q relation HTTP %d want %d", relation, response.Code, expected)
		}
	}
	var filters []string
	for _, req := range p.Calls() {
		if strings.HasSuffix(req.Method, "FindHosts") {
			filters = append(filters, string(req.Body))
		}
	}
	if len(filters) != 2 || !strings.Contains(strings.ToLower(filters[0]), "klhst_wks_owner_id = 0x000102030405060708090a0b0c0d0e0f") || !strings.Contains(filters[1], "KLHST_WKS_SESSION_USER_BINID") {
		t.Error("wrong relationship or binary user ID")
	}
	for _, input := range []string{`{}`, `{"login":"*"}`, `{"login":" "}`, `{"domain":"SALES"}`} {
		if r := workflowRequest(h, "POST", accountSearchPath, input); r.Code != 422 {
			t.Errorf("unsafe lookup returned %d", r.Code)
		}
	}
}
func TestOperationalReadsForeignAccount(t *testing.T) {
	for _, row := range []string{
		strings.Replace(testDeviceAccount, "Server\":0", "Server\":1", 1),
		strings.Replace(testDeviceAccount, "true", "false", 1),
		strings.Replace(testDeviceAccount, "AAECAwQFBgcICQoLDA0ODw==", "AA==", 1),
		strings.Replace(testDeviceAccount, "j.doe", "not-requested", 1),
	} {
		h, _, _ := accountObserver(t, row)
		if w := workflowRequest(h, "POST", accountSearchPath, `{"login":"j.doe","domain":"SALES"}`); w.Code != 502 {
			t.Errorf("unexpected identity in result HTTP %d", w.Code)
		}
	}
}
