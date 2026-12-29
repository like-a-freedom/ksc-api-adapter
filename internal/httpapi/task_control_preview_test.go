package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

type taskControlHTTPState struct {
	mu               sync.Mutex
	dataReads        int
	changeOnDataRead int
	running          int
	paused           int
	scheduled        int
	controlCalls     int
}

func TestTaskControlPreviewReportsOnlyConfirmedInstances(t *testing.T) {
	cases := []struct {
		name      string
		action    string
		running   int
		paused    int
		scheduled int
		wantCount float64
		wantPlan  bool
	}{
		{name: "active suspend", action: "suspend", running: 2, paused: 0, scheduled: 1, wantCount: 2, wantPlan: true},
		{name: "idle resume", action: "resume", running: 0, paused: 0, scheduled: 3, wantCount: 0},
		{name: "scheduled is not a live cancel target", action: "cancel", running: 0, paused: 0, scheduled: 3, wantCount: 0},
		{name: "paused cancel", action: "cancel", running: 1, paused: 2, scheduled: 3, wantCount: 3, wantPlan: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := &taskControlHTTPState{running: tc.running, paused: tc.paused, scheduled: tc.scheduled}
			client := newTaskControlHTTPClient(t, state)
			defer closeHTTPTestClient(t, client)
			h := newTaskControlHTTPHandler(t, client)
			ref, err := client.EncodeResourceRef(adapter.RefKindTask, "task-1")
			if err != nil {
				t.Fatal(err)
			}

			response := taskControlRequest(h, http.MethodPost, "/v1/tasks/"+ref.String()+"/"+tc.action+"/preview", "")
			if response.Code != http.StatusOK {
				t.Fatalf("preview = %d: %s", response.Code, response.Body.String())
			}
			var body struct {
				AffectedCount *float64       `json:"affected_count"`
				Proposed      map[string]any `json:"proposed"`
				Risks         []any          `json:"risks"`
				ETag          string         `json:"etag"`
			}
			if err := strictjsonDecodeTest(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode preview: %v", err)
			}
			if body.AffectedCount == nil || *body.AffectedCount != tc.wantCount {
				t.Fatalf("affected_count = %v, want %v (%s)", body.AffectedCount, tc.wantCount, response.Body.String())
			}
			if (body.Proposed != nil) != tc.wantPlan {
				t.Fatalf("proposed = %v, wantPlan=%v (%s)", body.Proposed, tc.wantPlan, response.Body.String())
			}
			if !tc.wantPlan && len(body.Risks) == 0 {
				t.Fatalf("ineligible preview must explain the risk/state boundary: %s", response.Body.String())
			}
			if body.ETag == "" {
				t.Fatal("preview did not return a task configuration ETag")
			}
		})
	}
}

func TestTaskControlRechecksDeploymentConfigurationBeforeDispatch(t *testing.T) {
	state := &taskControlHTTPState{paused: 1, changeOnDataRead: 3}
	client := newTaskControlHTTPClient(t, state)
	defer closeHTTPTestClient(t, client)
	h := newTaskControlHTTPHandler(t, client)
	ref, err := client.EncodeResourceRef(adapter.RefKindTask, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	path := "/v1/tasks/" + ref.String() + "/resume/preview"
	preview := taskControlRequest(h, http.MethodPost, path, "")
	if preview.Code != http.StatusOK {
		t.Fatalf("preview = %d: %s", preview.Code, preview.Body.String())
	}
	var body struct {
		ETag string `json:"etag"`
	}
	if err := strictjsonDecodeTest(preview.Body.Bytes(), &body); err != nil || body.ETag == "" {
		t.Fatalf("decode preview ETag: body=%s err=%v", preview.Body.String(), err)
	}

	// The preview reads configuration once. A write's resolver sees the same
	// configuration, then the pre-dispatch state check sees a changed version.
	write := taskControlRequest(h, http.MethodPost, strings.TrimSuffix(path, "/preview"), body.ETag)
	if write.Code != http.StatusPreconditionFailed {
		t.Fatalf("resume with changed configuration = %d, want 412: %s", write.Code, write.Body.String())
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.controlCalls != 0 {
		t.Fatalf("resume dispatched %d times after configuration changed", state.controlCalls)
	}
}

func TestTaskControlWriteRequiresIfMatch(t *testing.T) {
	state := &taskControlHTTPState{paused: 1}
	client := newTaskControlHTTPClient(t, state)
	defer closeHTTPTestClient(t, client)
	h := newTaskControlHTTPHandler(t, client)
	ref, err := client.EncodeResourceRef(adapter.RefKindTask, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	write := taskControlRequest(h, http.MethodPost, "/v1/tasks/"+ref.String()+"/resume", "")
	if write.Code != http.StatusPreconditionRequired {
		t.Fatalf("resume without If-Match = %d, want 428: %s", write.Code, write.Body.String())
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.dataReads != 0 || state.controlCalls != 0 {
		t.Fatalf("missing If-Match read task data %d times or dispatched control %d times", state.dataReads, state.controlCalls)
	}
}

func TestTaskControlWriteAcceptsFreshConfigurationAndConfirmedState(t *testing.T) {
	state := &taskControlHTTPState{paused: 1}
	client := newTaskControlHTTPClient(t, state)
	defer closeHTTPTestClient(t, client)
	h := newTaskControlHTTPHandler(t, client)
	ref, err := client.EncodeResourceRef(adapter.RefKindTask, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	path := "/v1/tasks/" + ref.String() + "/resume/preview"
	preview := taskControlRequest(h, http.MethodPost, path, "")
	if preview.Code != http.StatusOK {
		t.Fatalf("preview = %d: %s", preview.Code, preview.Body.String())
	}
	var body struct {
		ETag string `json:"etag"`
	}
	if err := strictjsonDecodeTest(preview.Body.Bytes(), &body); err != nil || body.ETag == "" {
		t.Fatalf("decode preview ETag: body=%s err=%v", preview.Body.String(), err)
	}

	write := taskControlRequest(h, http.MethodPost, strings.TrimSuffix(path, "/preview"), body.ETag)
	if write.Code != http.StatusOK {
		t.Fatalf("resume with fresh configuration = %d: %s", write.Code, write.Body.String())
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.controlCalls != 1 {
		t.Fatalf("resume dispatched %d times, want one", state.controlCalls)
	}
}

func TestOrdinaryRunPreviewStillProposesRunForIdleTask(t *testing.T) {
	state := &taskControlHTTPState{}
	client := newTaskControlHTTPClient(t, state)
	defer closeHTTPTestClient(t, client)
	h := newTaskControlHTTPHandler(t, client)
	ref, err := client.EncodeResourceRef(adapter.RefKindTask, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	response := taskControlRequest(h, http.MethodPost, "/v1/tasks/"+ref.String()+"/run/preview", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"proposed"`) {
		t.Fatalf("ordinary run preview changed semantics: %d %s", response.Code, response.Body.String())
	}
}

func newTaskControlHTTPClient(t *testing.T, state *taskControlHTTPState) *adapter.Client {
	t.Helper()
	fixture := httpSearchFixture{override: func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/Tasks.GetTaskGroup":
			writeHTTPResponse(t, w, `{"PxgRetVal":-1}`)
		case "/api/v1.0/Tasks.GetTask":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"TASK_UNIQUE_ID":"task-1","TASK_NAME":"Remote Installation","DisplayName":"Lab task","TASK_PRODUCT_NAME":"Product","TASK_VERSION":"1.0"}}`)
		case "/api/v1.0/Tasks.GetTaskData":
			state.mu.Lock()
			state.dataReads++
			dataRead := state.dataReads
			changed := state.changeOnDataRead > 0 && dataRead >= state.changeOnDataRead
			state.mu.Unlock()
			version := "one"
			if changed {
				version = "two"
			}
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"TASKSCH_TYPE":0,"TASK_INFO_PARAMS":{"DisplayName":"%s","klprts-TaskScheduleSubtype":256},"TASK_ADDITIONAL_PARAMS":{"KLTSK_RI_USE_NAGENT":true}}}`, version))
		case "/api/v1.0/Tasks.GetTaskStartEvent":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"EVENT_TYPE":"PRTS_EVENT_NONE"}}`)
		case "/api/v1.0/Tasks.GetTaskStatistics":
			state.mu.Lock()
			running, paused, scheduled := state.running, state.paused, state.scheduled
			state.mu.Unlock()
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"type":"params","value":{"2":%d,"32":%d,"64":%d}}}`, running, scheduled, paused))
		case "/api/v1.0/Tasks.ResumeTask", "/api/v1.0/Tasks.SuspendTask", "/api/v1.0/Tasks.CancelTask":
			state.mu.Lock()
			state.controlCalls++
			state.mu.Unlock()
			writeHTTPResponse(t, w, `{}`)
		default:
			return false
		}
		return true
	}}
	client, _, _ := newSearchHTTPTestClient(t, fixture, allowHTTPIntent)
	return client
}

func newTaskControlHTTPHandler(t *testing.T, client *adapter.Client) *Handler {
	t.Helper()
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration: client.TargetGeneration(),
		AllowedImpacts:   []adapter.Impact{adapter.ImpactRead, adapter.ImpactUpdate, adapter.ImpactExecute},
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(HandlerConfig{Client: client, BearerToken: bearerCanary, MaxInFlight: 2, MaxQueue: 2, Policy: policy})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func taskControlRequest(h http.Handler, method, path, etag string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	request.Header.Set("Authorization", "Bearer "+bearerCanary)
	if etag != "" {
		request.Header.Set("If-Match", etag)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	return response
}

func strictjsonDecodeTest(raw []byte, dst any) error { return json.Unmarshal(raw, dst) }
