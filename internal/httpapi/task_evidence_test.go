package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const sampleHostState = `{"type":"params","value":{"hostname":"private-host","hostdn":"Desk","state_code":16,"state_descr":"Installer returned 1603","try_count":2,"completed_percent":50,"start_time":{"type":"datetime","value":"2026-12-29T04:30:00Z"},"finish_time":{"type":"datetime","value":"2026-12-29T04:31:00Z"},"src_event_id":{"type":"long","value":9007199254740993}}}`
const sampleTaskEvent = `{"type":"params","value":{"KLVSRV_ID":0,"hostname":"private-host","hostdn":"Desk","task_display_name":"Deploy","event_db_id":{"type":"long","value":9007199254740993},"event_type":"KLPRCI_TaskState","task_new_state":3,"rise_time":{"type":"datetime","value":"2026-12-29T04:31:00Z"},"GNRL_EA_DESCRIPTION":"Installer returned 1603","extra":"unwanted"}}`
const sampleTimeRange = `{"from":"2026-12-29T04:31:00Z","until":"2026-12-29T05:30:00Z"}`

func taskEvidencePeer(t *testing.T, rows string, n int) (*Handler, *kscapitest.Peer, string, string) {
	t.Helper()
	client, peer := newHTTPTestClient(t, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/HostGroup.GetHostInfo":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"private-host","KLHST_INSTANCEID":"inst-1","KLHST_WKS_GROUPID":0,"KLVSRV_ID":0,"KLHST_WKS_DN":"Desk"}}`)
		case "/api/v1.0/Tasks.ResetHostIteratorForTaskStatusEx":
			writeHTTPResponse(t, w, `{"strHostIteratorId":"hidden-handle"}`)
		case "/api/v1.0/Tasks.GetTaskGroup":
			writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/Tasks.GetTaskHistory", "/api/v1.0/EventProcessingFactory.CreateEventProcessing2":
			writeHTTPResponse(t, w, `{"strIteratorId":"hidden-handle"}`)
		case "/api/v1.0/Tasks.GetHostStatusRecordsCount", "/api/v1.0/EventProcessing.GetRecordCount":
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d}`, n))
		case "/api/v1.0/Tasks.GetHostStatusRecordRange":
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"pParHostStatus":{"statuses":[%s]}}`, n, rows))
		case "/api/v1.0/EventProcessing.GetRecordRange":
			writeHTTPResponse(t, w, `{"pParamsEvents":{"KLEVP_EVENT_RANGE_ARRAY":[`+rows+`]}}`)
		case "/api/v1.0/Tasks.ReleaseHostStatusIterator", "/api/v1.0/EventProcessing.ReleaseIterator":
			writeHTTPResponse(t, w, `{}`)
		default:
			return false
		}
		return true
	})
	t.Cleanup(func() { closeHTTPTestClient(t, client) })
	task, err := client.EncodeResourceRef(adapter.RefKindTask, "100")
	if err != nil {
		t.Fatal(err)
	}
	key, e := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
	if e != nil {
		t.Fatal(e)
	}
	dev := makeSignedTestDeviceRef(t, key, "http-test-generation", "private-host", "inst-1")
	h := newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2)
	return h, peer, "/v1/tasks/" + task.String(), "/v1/devices/" + dev.String() + "/task-history"
}

func TestTaskWorkflowResults(t *testing.T) {
	h, p, path, _ := taskEvidencePeer(t, sampleHostState, 1)
	path += "/results"
	w := workflowRequest(h, "POST", path, `{"state":"failed","include_details":true}`)
	if w.Code != 200 {
		t.Fatalf("host states HTTP %d", w.Code)
	}
	body := w.Body.String()
	for _, s := range []string{`"state":"failed"`, `"state_code":16`, `"attempts":2`, `"device_name":"Desk"`, `"record_ref":`, `"source_event_id":"9007199254740993"`, `"scope":"latest_by_target"`, `"run_correlation":"unavailable"`, "Installer returned 1603"} {
		if !strings.Contains(body, s) {
			t.Errorf("missing %s", s)
		}
	}
	for _, s := range []string{"hidden-handle", "error_code", "run_id", "device_ref"} {
		if strings.Contains(body, s) {
			t.Errorf("unexpected %s", s)
		}
	}
	plain := workflowRequest(h, "POST", path, `{}`)
	if plain.Code != 200 || strings.Contains(plain.Body.String(), "Installer") {
		t.Fatal("details should be opt-in")
	}
	for _, call := range p.Calls() {
		if call.Method != "/api/v1.0/Tasks.ResetHostIteratorForTaskStatusEx" {
			continue
		}
		var request struct {
			Mask   int      `json:"nHostStateMask"`
			Fields []string `json:"pFields2Return"`
			Order  []struct {
				Type  string `json:"type"`
				Value struct {
					Name string `json:"Name"`
					Asc  bool   `json:"Asc"`
				} `json:"value"`
			} `json:"pFields2Order"`
		}
		if err := json.Unmarshal(call.Body, &request); err != nil {
			t.Fatalf("decode host status iterator request: %v", err)
		}
		hasDetails := false
		for _, field := range request.Fields {
			if field == "state_descr" {
				hasDetails = true
			}
		}
		wantMask := 127
		if hasDetails {
			wantMask = 16
		}
		if request.Mask != wantMask || len(request.Fields) == 0 || len(request.Order) != len(request.Fields) {
			t.Errorf("host status fields/mask/order = %v/%d/%d", request.Fields, request.Mask, len(request.Order))
			continue
		}
		for i, field := range request.Fields {
			if request.Order[i].Type != "params" || request.Order[i].Value.Name != field || !request.Order[i].Value.Asc {
				t.Errorf("host result order[%d] = %+v, want ascending %q", i, request.Order[i], field)
			}
		}
	}
	if countHTTPCalls(p.Calls(), "/api/v1.0/Tasks.ReleaseHostStatusIterator") != 2 {
		t.Fatal("missing host status cleanup")
	}
	if w = workflowRequest(h, "POST", path, `{"state":"not_a_state"}`); w.Code != 422 {
		t.Fatal("accepted invalid state")
	}
}

func TestTaskWorkflowEvents(t *testing.T) {
	current := strings.NewReplacer(`"task_new_state":3`, `"task_new_state":4`, "04:31:00", "04:40:00", "0993", "0994").Replace(sampleTaskEvent)
	syncEvent := strings.NewReplacer("KLPRCI_TaskState", "KLEVP_GroupTaskSyncState", `"task_new_state":3`, `"task_new_state":1`, "04:31:00", "04:38:00", "0993", "0995").Replace(sampleTaskEvent)
	h, p, path, device := taskEvidencePeer(t, current+","+syncEvent+","+sampleTaskEvent, 3)
	for _, url := range []string{path + "/history", device} {
		w := workflowRequest(h, "POST", url, sampleTimeRange)
		var page struct {
			Items []struct {
				State string
				ID    string `json:"event_id"`
			}
			Scope string
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 3 {
			t.Fatalf("history HTTP %d", w.Code)
		}
		if page.Scope != "events" || page.Items[0].State != "succeeded" || page.Items[1].State != "modified" || page.Items[2].State != "failed" || page.Items[2].ID != "9007199254740993" {
			t.Error("lost transition or incorrectly mapped a synchronization state")
		}
		for _, s := range []string{"unwanted", "hidden-handle", "run_id", "Installer returned"} {
			if strings.Contains(w.Body.String(), s) {
				t.Errorf("leaked %q", s)
			}
		}
	}
	for _, call := range p.Calls() {
		data := string(call.Body)
		if strings.HasSuffix(call.Method, "GetTaskHistory") || strings.HasSuffix(call.Method, "CreateEventProcessing2") {
			for _, token := range []string{"KLEVP_EVENT_RISE_TIME_LEAST", "KLEVP_EVENT_RISE_TIME_GREATEST", `"EVP_INCLUDE_VS":false`, "04:31:00Z", "05:30:00Z"} {
				if !strings.Contains(data, token) {
					t.Errorf("missing filter %q", token)
				}
			}
		}
		if strings.HasSuffix(call.Method, "CreateEventProcessing2") && !strings.Contains(data, `"KLEVP_EVENT_HOST":"private-host"`) {
			t.Error("missing host scope")
		}
	}
	if countHTTPCalls(p.Calls(), "/api/v1.0/EventProcessing.ReleaseIterator") != 2 {
		t.Fatal("leaked event iterator")
	}
	for _, body := range []string{"{}", strings.ReplaceAll(sampleTimeRange, "05:30", "04:31"), strings.ReplaceAll(sampleTimeRange, "05:30", "03:10"), strings.ReplaceAll(sampleTimeRange, "05:30:00Z", "05:30:00"), strings.ReplaceAll(sampleTimeRange, "05:30:00Z", "05:30:00.8Z")} {
		if w := workflowRequest(h, "POST", path+"/history", body); w.Code != 422 {
			t.Errorf("invalid history window HTTP %d", w.Code)
		}
	}
}

func TestTaskWorkflowUnknownEvidence(t *testing.T) {
	for _, tc := range []struct {
		row    string
		count  int
		device bool
		want   int
	}{
		{"", 0, false, 200}, {"", 1, false, 502},
		{strings.Replace(sampleTaskEvent, "04:31:00", "05:30:00", 1), 1, false, 502},
		{strings.Replace(sampleTaskEvent, "private-host", "outside-host", 1), 1, true, 502},
		{strings.Replace(sampleTaskEvent, `"KLVSRV_ID":0`, `"KLVSRV_ID":3`, 1), 1, false, 502},
		{strings.Replace(sampleTaskEvent, "KLPRCI_TaskState", "outside_scope", 1), 1, true, 502},
	} {
		h, p, path, device := taskEvidencePeer(t, tc.row, tc.count)
		url := path + "/history"
		if tc.device {
			url = device
		}
		w := workflowRequest(h, "POST", url, sampleTimeRange)
		if w.Code != tc.want || countHTTPCalls(p.Calls(), "/api/v1.0/EventProcessing.ReleaseIterator") != 1 {
			t.Errorf("history HTTP %d want %d with cleanup", w.Code, tc.want)
		}
	}
}

func TestTaskWorkflowCancelReleasesIterator(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client, peer := newHTTPTestClient(t, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/Tasks.GetTaskHistory":
			writeHTTPResponse(t, w, `{"strIteratorId":"must-be-released"}`)
		case "/api/v1.0/Tasks.GetTaskGroup":
			writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/EventProcessing.GetRecordCount":
			cancel()
			writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
		case "/api/v1.0/EventProcessing.ReleaseIterator":
			writeHTTPResponse(t, w, `{}`)
		default:
			return false
		}
		return true
	})
	defer closeHTTPTestClient(t, client)
	_, err := client.Tasks().History(ctx, "100", adapter.TaskHistoryQuery{From: "2026-01-03T00:00:00+03:00", Until: "2026-01-03T00:01:00+03:00"})
	if err == nil || countHTTPCalls(peer.Calls(), "/api/v1.0/EventProcessing.ReleaseIterator") != 1 {
		t.Error("cancellation did not fail and release the iterator exactly once")
	}
}

func TestTaskWorkflowMalformedResult(t *testing.T) {
	for _, tc := range []struct {
		row, query string
		status     int
	}{
		{sampleHostState, `{"state":"running"}`, 502},
		{`{"hostdn":"Desk"}`, `{}`, 502},
		{`{"state_code":2}`, `{}`, 502},
		{`{"state_code":128,"hostdn":"Desk"}`, `{}`, 200},
		{`{"state_code":2,"hostdn":"Desk","try_count":-2}`, `{}`, 502},
	} {
		h, p, path, _ := taskEvidencePeer(t, tc.row, 1)
		w := workflowRequest(h, "POST", path+"/results", tc.query)
		if w.Code != tc.status || countHTTPCalls(p.Calls(), "/api/v1.0/Tasks.ReleaseHostStatusIterator") != 1 {
			t.Errorf("status %d, want %d with release", w.Code, tc.status)
		}
		if tc.status == 200 && (!strings.Contains(w.Body.String(), `"state":"unknown"`) || strings.Contains(w.Body.String(), "attempts")) {
			t.Error("unknown state or missing counter was overwritten")
		}
	}
}
