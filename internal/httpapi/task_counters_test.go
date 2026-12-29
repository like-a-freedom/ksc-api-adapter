package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	kscapitest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestTaskReadCounterHTTPContracts(t *testing.T) {
	client, peer := newHTTPTestClient(t, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/Tasks.GetTask":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"TASK_UNIQUE_ID":"100","TASK_NAME":"DoUpdate","DisplayName":"Task fixture"}}`)
			return true
		case "/api/v1.0/Tasks.GetTaskGroup":
			writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
			return true
		case "/api/v1.0/Tasks.GetTaskStatistics":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"2":0,"16":1,"KLTSK_NEED_RBT_CNT":0}}}`)
			return true
		case "/api/v1.0/Tasks.GetTaskStatistics2":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"4":0,"GNRL_COMPLETED_PERCENT":0,"KLTSK_ERR_REASONS_CNT":{"type":"params","value":{"5":2}}}}}`)
			return true
		default:
			return false
		}
	})
	t.Cleanup(func() { closeHTTPTestClient(t, client) })

	ref, err := client.EncodeResourceRef(adapter.RefKindTask, "100")
	if err != nil {
		t.Fatalf("EncodeResourceRef: %v", err)
	}
	handler := newHTTPTestHandler(t, client, nil, 2, 2)
	path := "/v1/tasks/" + ref.String()

	response := perform(handler, http.MethodGet, path, bearerCanary)
	if response.Code != http.StatusOK {
		t.Fatalf("GET task = %d: %s", response.Code, response.Body.String())
	}
	var summary struct {
		ID   string
		Name string
	}
	if err := json.Unmarshal(response.Body.Bytes(), &summary); err != nil {
		t.Fatalf("decode task summary response: %v", err)
	}
	if summary.ID != "100" || summary.Name != "DoUpdate" {
		t.Fatalf("unexpected task summary response: %+v", summary)
	}

	response = perform(handler, http.MethodGet, path+"/stats", bearerCanary)
	if response.Code != http.StatusOK {
		t.Fatalf("GET task stats = %d: %s", response.Code, response.Body.String())
	}
	var stats struct {
		Running           int64
		Failed            int64
		NeedReboot        int64
		AvailableCounters []string `json:"available_counters"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode task stats response: %v", err)
	}
	if stats.Running != 0 || stats.Failed != 1 || stats.NeedReboot != 0 {
		t.Fatalf("unexpected task stats response: %+v", stats)
	}
	if len(stats.AvailableCounters) != 3 || stats.AvailableCounters[0] != "Running" || stats.AvailableCounters[1] != "Failed" || stats.AvailableCounters[2] != "NeedReboot" {
		t.Fatalf("task stats availability = %#v", stats.AvailableCounters)
	}

	response = perform(handler, http.MethodGet, path+"/stats2", bearerCanary)
	if response.Code != http.StatusOK {
		t.Fatalf("GET task stats2 = %d: %s", response.Code, response.Body.String())
	}
	var stats2 struct {
		Succeeded         int64
		CompletedPercent  int64
		Failed            int64
		ErrorReasons      map[string]int64
		AvailableCounters []string `json:"available_counters"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &stats2); err != nil {
		t.Fatalf("decode task stats2 response: %v", err)
	}
	if stats2.Succeeded != 0 || stats2.CompletedPercent != 0 || stats2.Failed != 0 {
		t.Fatalf("unexpected task stats2 counters: %+v", stats2)
	}
	if len(stats2.AvailableCounters) != 2 || stats2.AvailableCounters[0] != "Succeeded" || stats2.AvailableCounters[1] != "CompletedPercent" {
		t.Fatalf("task stats2 availability = %#v", stats2.AvailableCounters)
	}
	if len(stats2.ErrorReasons) != 1 || stats2.ErrorReasons["5"] != 2 {
		t.Fatalf("task error reason class counts = %#v", stats2.ErrorReasons)
	}
	peerCalls := map[string]int{}
	for _, call := range peer.Calls() {
		if call.Method == "/api/v1.0/Tasks.GetTask" || call.Method == "/api/v1.0/Tasks.GetTaskStatistics" || call.Method == "/api/v1.0/Tasks.GetTaskStatistics2" {
			peerCalls[call.Method]++
			if !containsTaskID(call.Body) {
				t.Errorf("native request %s omitted task ID", call.Method)
			}
		}
	}
	if peerCalls["/api/v1.0/Tasks.GetTask"] != 1 || peerCalls["/api/v1.0/Tasks.GetTaskStatistics"] != 1 || peerCalls["/api/v1.0/Tasks.GetTaskStatistics2"] != 1 {
		t.Fatalf("native read counts = %#v", peerCalls)
	}
}

func containsTaskID(body []byte) bool {
	var request map[string]any
	if err := json.Unmarshal(body, &request); err != nil {
		return false
	}
	return request["strTask"] == "100"
}
