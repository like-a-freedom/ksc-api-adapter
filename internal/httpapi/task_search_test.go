package httpapi

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const sampleTaskRow = `{"type":"params","value":{"strTask":"provider-private-a","strGroupTaskId":"104","txtDisplayName":"Deploy","TASK_NAME":"Remote Installation","TASKID_PRODUCT_NAME":"1093","TASKID_PRODUCT_VERSION":"1.0.0.0","nVServerId":0,"nGroupId":17,"strGroupName":"Pilot","nDestinationType":0,"bApplyToSlaves":false,"nFinishedFailCount":2,"RawSecret":"never-return"}}`

func taskListTestPeer(t *testing.T, rows string, count int, extra testOverride) (*Handler, *adapter.Client, *kscapitest.Peer) {
	t.Helper()
	client, peer := newHTTPTestClient(t, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) bool {
		if extra != nil && extra(w, r, call) {
			return true
		}
		switch call.Method {
		case "/api/v1.0/SrvView.ResetIterator":
			writeHTTPResponse(t, w, `{"wstrIteratorId":"do-not-return-handle"}`)
		case "/api/v1.0/SrvView.GetRecordCount":
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d}`, count))
		case "/api/v1.0/SrvView.GetRecordRange":
			writeHTTPResponse(t, w, `{"pRecords":{"KLCSP_ITERATOR_ARRAY":[`+rows+`]}}`)
		case "/api/v1.0/SrvView.ReleaseIterator":
			writeHTTPResponse(t, w, `{}`)
		default:
			return false
		}
		return true
	})
	t.Cleanup(func() { closeHTTPTestClient(t, client) })
	return newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2), client, peer
}
func TestTaskWorkflowSearch(t *testing.T) {
	second := strings.NewReplacer("provider-private-a", "provider-private-b", `"104"`, `"105"`, ":17,", ":18,", "Pilot", "Payroll").Replace(sampleTaskRow)
	h, client, peer := taskListTestPeer(t, sampleTaskRow+","+second, 2, nil)
	want := `{"name":"Deploy","product":"1093","limit":2}`
	w := workflowRequest(h, "POST", "/v1/tasks/search", want)
	var p struct {
		Total, Returned int
		Coverage        string
		Items           []struct {
			Ref, Name, Product, Kind, Assignment string
			Group                                string `json:"group_ref"`
			Failed                               *int   `json:"failed"`
		}
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Total != 2 || p.Returned != 2 || p.Coverage != "complete" || len(p.Items) != 2 {
		t.Fatalf("expected 2 tasks, HTTP %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "do-not-return") || strings.Contains(w.Body.String(), "never-return") || strings.Contains(w.Body.String(), "provider-private") {
		t.Fatal("leaked internal data")
	}
	for n, i := range p.Items {
		id, ok := client.VerifyResourceRef(i.Ref, adapter.RefKindTask)
		group, allowed := client.ResolveGroupID(i.Group)
		if !ok || id != fmt.Sprint(n+104) || !allowed || group != int64(17+n) || i.Name != "Deploy" || i.Assignment != "group" || i.Kind != "Remote Installation" || i.Product != "1093" || i.Failed == nil || *i.Failed != 2 {
			t.Errorf("incomplete or misidentified task %d", n)
		}
	}
	for _, call := range peer.Calls() {
		if !strings.Contains(call.Method, "SrvView.") {
			continue
		}
		if call.Session != "http-test-session" {
			t.Errorf("lost session in %s", call.Method)
		}
		if strings.HasSuffix(call.Method, ".ResetIterator") {
			var input struct {
				Filter string `json:"wstrFilter"`
				View   string `json:"wstrViewName"`
			}
			if json.Unmarshal(call.Body, &input) != nil || input.View != "GroupTasksSrvView" || !strings.Contains(input.Filter, `txtDisplayName = "*Deploy*"`) || !strings.Contains(input.Filter, `TASKID_PRODUCT_NAME = "1093"`) {
				t.Error("wrong task criteria")
			}
		} else if !strings.Contains(string(call.Body), `"wstrIteratorId":"do-not-return-handle"`) {
			t.Error("iterator was lost")
		}
	}
	if countHTTPCalls(peer.Calls(), "/api/v1.0/SrvView.ReleaseIterator") != 1 {
		t.Error("leaked iterator")
	}
}

func TestTaskWorkflowLimits(t *testing.T) {
	h, _, peer := taskListTestPeer(t, sampleTaskRow, 4, nil)
	for _, invalid := range []string{`{"limit":0}`, `{"limit":101}`, `{"offset":-1}`, `{"name":"*"}`, `{"product":"?"}`, `{"wstrFilter":"no"}`} {
		if w := workflowRequest(h, "POST", "/v1/tasks/search", invalid); w.Code != 422 {
			t.Fatalf("invalid task input: HTTP %d", w.Code)
		}
	}
	if len(peer.Calls()) != 0 {
		t.Fatal("invalid input reached KSC")
	}
	w := workflowRequest(h, "POST", "/v1/tasks/search", `{"offset":1,"limit":1}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"next_offset":2`) || !strings.Contains(w.Body.String(), `"coverage":"truncated"`) {
		t.Fatalf("missing continuation, HTTP %d", w.Code)
	}
	for _, call := range peer.Calls() {
		if strings.HasSuffix(call.Method, "GetRecordRange") && (!strings.Contains(string(call.Body), `"nStart":1`) || !strings.Contains(string(call.Body), `"nEnd":1`)) {
			t.Error("range must be inclusive")
		}
	}
}
func TestTaskWorkflowSearchCleanup(t *testing.T) {
	for _, row := range []string{"", `{"type":"params","value":{"nVServerId":0}}`, strings.Replace(sampleTaskRow, `"nVServerId":0`, `"nVServerId":9`, 1)} {
		h, _, peer := taskListTestPeer(t, row, 1, nil)
		w := workflowRequest(h, "POST", "/v1/tasks/search", `{}`)
		if w.Code < 400 || strings.Contains(w.Body.String(), "Deploy") || countHTTPCalls(peer.Calls(), "/api/v1.0/SrvView.ReleaseIterator") != 1 {
			t.Errorf("unverified task or leak, HTTP %d", w.Code)
		}
	}
}

func TestTaskWorkflowSearchFailedRead(t *testing.T) {
	for _, stage := range []string{"GetRecordCount", "GetRecordRange", "ReleaseIterator"} {
		h, _, peer := taskListTestPeer(t, sampleTaskRow, 1, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
			if strings.HasSuffix(call.Method, "."+stage) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return true
			}
			return false
		})
		w := workflowRequest(h, "POST", "/v1/tasks/search", `{}`)
		if stage == "ReleaseIterator" {
			if w.Code != 200 || !strings.Contains(w.Body.String(), "cleanup_failed") {
				t.Errorf("release lost primary result: %d %s", w.Code, w.Body.String())
			}
		} else if w.Code < 400 || strings.Contains(w.Body.String(), "do-not-return") {
			t.Errorf("error at %s masked: %d", stage, w.Code)
		}
		if countHTTPCalls(peer.Calls(), "/api/v1.0/SrvView.ReleaseIterator") != 1 || countHTTPCalls(peer.Calls(), "/api/v1.0/Session.StartSession") != 1 {
			t.Error("wrong cleanup or unexpected replay")
		}
	}
}
