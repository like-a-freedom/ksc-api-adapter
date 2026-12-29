package kscapiadapter_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func workflowTaskRow(group int) string {
	return fmt.Sprintf(`{"type":"params","value":{"strTask":"provider-private","strGroupTaskId":"task-42","nGroupTaskId":42,"txtDisplayName":"Deploy","TASK_NAME":"Install","TASKID_PRODUCT_NAME":"Vendor","TASKID_PRODUCT_VERSION":"2.1","nVServerId":0,"nGroupId":%d,"strGroupName":"Pilot","nDestinationType":0,"bApplyToSlaves":false,"nFinishedFailCount":2,"credential":"never-return"}}`, group)
}

func TestWorkflowTaskSearchFiltersBoundsAndContinuation(t *testing.T) {
	key, group, _ := workflowIdentity(t, []searchFixtureRow{searchRow("seed", "seed-agent", 55, 0)})
	row := workflowTaskRow(55)
	var resetBody string
	c, peer := newWorkflowClient(t, key, nil, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		if call.Method == "/api/v1.0/HostGroup.GroupIdUnassigned" {
			writeResponse(t, w, `{"PxgRetVal":55}`)
			return true
		}
		if call.Method == "/api/v1.0/SrvView.ResetIterator" {
			resetBody = string(call.Body)
		}
		return workflowViewRoute(t, w, call, []string{row}, 3)
	})
	defer closeAdapterClient(t, c)
	zero := 0
	for _, query := range []adapter.TaskSearch{
		{PageRequest: adapter.PageRequest{Limit: &zero}},
		{PageRequest: adapter.PageRequest{Offset: -1}},
	} {
		if _, err := c.Tasks().Search(context.Background(), query); !isWorkflowCode(err, adapter.ErrInvalidRequest) {
			t.Fatalf("invalid page request error = %v", err)
		}
	}
	if len(peer.Calls()) != 0 {
		t.Fatal("invalid page bounds reached KSC")
	}
	limit := 1
	page, err := c.Tasks().Search(context.Background(), adapter.TaskSearch{
		PageRequest: adapter.PageRequest{Offset: 1, Limit: &limit},
		Group:       &group, Name: "Deploy", Product: "Vendor", Kind: "Install",
	})
	if err != nil || len(page.Items) != 1 || page.Returned != 1 || page.Total != 3 || !page.HasMore || page.NextOffset == nil || *page.NextOffset != 2 || page.Coverage != adapter.CoverageTruncated {
		t.Fatalf("task page=%+v err=%v", page, err)
	}
	item := page.Items[0]
	id, ok := c.VerifyResourceRef(item.Ref.String(), adapter.RefKindTask)
	if !ok || id != "task-42" || item.Name != "Deploy" || item.Kind != "Install" || item.Product != "Vendor" || item.Assignment != "group" || item.GroupRef == nil || item.GroupName != "Pilot" || item.Failed == nil || *item.Failed != 2 {
		t.Fatalf("task item=%+v, verified id=%q", item, id)
	}
	var request struct {
		View   string `json:"wstrViewName"`
		Filter string `json:"wstrFilter"`
	}
	if err := json.Unmarshal([]byte(resetBody), &request); err != nil {
		t.Fatalf("decode task search request: %v", err)
	}
	if request.View != "GroupTasksSrvView" {
		t.Errorf("task search view=%q", request.View)
	}
	for _, token := range []string{"(nVServerId = 0)", "(nGroupId = 55)", `txtDisplayName = "*Deploy*"`, `TASKID_PRODUCT_NAME = "Vendor"`, `TASK_NAME = "Install"`} {
		if !strings.Contains(request.Filter, token) {
			t.Errorf("task search omitted filter %q: %s", token, request.Filter)
		}
	}
	encoded, err := json.Marshal(page)
	if err != nil || strings.Contains(string(encoded), "provider-private") || strings.Contains(string(encoded), "never-return") || strings.Contains(string(encoded), "workflow-view") {
		t.Fatalf("task response leaked iterator or private columns: %s (%v)", encoded, err)
	}
}

func TestWorkflowTaskSearchDropsRowsWhenGroupAccessIsRevoked(t *testing.T) {
	key, group, _ := workflowIdentity(t, []searchFixtureRow{searchRow("seed", "seed-agent", 55, 0)})
	resolvedChecks := 0
	authorize := func(_ context.Context, intent adapter.Intent) error {
		if intent.Operation == adapter.OpSearchTasks && intent.ResolvedGroupID != nil {
			resolvedChecks++
			if resolvedChecks == 2 {
				return errors.New("group access revoked")
			}
		}
		return nil
	}
	c, peer := newWorkflowClient(t, key, authorize, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		if call.Method == "/api/v1.0/HostGroup.GroupIdUnassigned" {
			writeResponse(t, w, `{"PxgRetVal":55}`)
			return true
		}
		return workflowViewRoute(t, w, call, []string{workflowTaskRow(55)}, 1)
	})
	defer closeAdapterClient(t, c)
	page, err := c.Tasks().Search(context.Background(), adapter.TaskSearch{Group: &group, Limit: intPointer(1)})
	if !isWorkflowCode(err, adapter.ErrNotFound) || len(page.Items) != 0 || page.Returned != 0 || page.Total != 0 {
		t.Fatalf("revoked group returned page=%+v err=%v", page, err)
	}
	if resolvedChecks != 2 || count(peer.Calls(), "/api/v1.0/SrvView.GetRecordRange") != 1 {
		t.Fatalf("resolved policy checks=%d, range calls=%d", resolvedChecks, count(peer.Calls(), "/api/v1.0/SrvView.GetRecordRange"))
	}
}

func isWorkflowCode(err error, code adapter.ErrorCode) bool {
	var apiErr *adapter.Error
	return errors.As(err, &apiErr) && apiErr.Code == code
}

func intPointer(value int) *int { return &value }

const workflowHostResult = `{"type":"params","value":{"hostname":"host-a","hostdn":"Desk","state_code":16,"try_count":2,"completed_percent":50,"state_descr":"installer failed","src_event_id":{"type":"long","value":9007199254740993}}}`
const workflowTaskEvent = `{"type":"params","value":{"KLVSRV_ID":0,"hostname":"host-a","hostdn":"Desk","task_display_name":"Deploy","event_db_id":{"type":"long","value":9007199254740993},"event_type":"KLPRCI_TaskState","task_new_state":3,"rise_time":{"type":"datetime","value":"2026-12-29T04:31:00Z"},"GNRL_EA_DESCRIPTION":"installer failed"}}`

func workflowEvidenceRoute(t *testing.T, w http.ResponseWriter, call kscapitest.Call, row string, failRange bool) bool {
	t.Helper()
	switch call.Method {
	case "/api/v1.0/Tasks.ResetHostIteratorForTaskStatusEx":
		writeResponse(t, w, `{"strHostIteratorId":"workflow-results"}`)
	case "/api/v1.0/Tasks.GetHostStatusRecordsCount", "/api/v1.0/EventProcessing.GetRecordCount":
		writeResponse(t, w, `{"PxgRetVal":1}`)
	case "/api/v1.0/Tasks.GetHostStatusRecordRange":
		writeResponse(t, w, `{"PxgRetVal":1,"pParHostStatus":{"statuses":[`+row+`]}}`)
	case "/api/v1.0/Tasks.ReleaseHostStatusIterator", "/api/v1.0/EventProcessing.ReleaseIterator":
		writeResponse(t, w, `{}`)
	case "/api/v1.0/Tasks.GetTaskHistory":
		writeResponse(t, w, `{"strIteratorId":"workflow-history"}`)
	case "/api/v1.0/EventProcessing.GetRecordRange":
		if failRange {
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		writeResponse(t, w, `{"pParamsEvents":{"KLEVP_EVENT_RANGE_ARRAY":[`+row+`]}}`)
	default:
		return false
	}
	return true
}

func TestWorkflowTaskResultsPreserveLatestTargetSemanticsAndMissingTimes(t *testing.T) {
	key := workflowKey(t)
	var resetBody string
	c, peer := newWorkflowClient(t, key, nil, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		if call.Method == "/api/v1.0/Tasks.ResetHostIteratorForTaskStatusEx" {
			resetBody = string(call.Body)
		}
		return workflowEvidenceRoute(t, w, call, workflowHostResult, false)
	})
	defer closeAdapterClient(t, c)
	page, err := c.Tasks().Results(context.Background(), "task-42", adapter.TaskResultQuery{
		State: "failed", IncludeDetails: true,
	})
	if err != nil || page.Scope != "latest_by_target" || page.RunCorrelation != "unavailable" || page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("task results=%+v err=%v", page, err)
	}
	item := page.Items[0]
	if item.State != "failed" || item.StateCode != 16 || item.Attempts == nil || *item.Attempts != 2 || item.StartedAt != nil || item.FinishedAt != nil || item.Details != "installer failed" || item.SourceEventID != "9007199254740993" || item.RecordRef == nil {
		t.Fatalf("task result lost available values or invented timestamps: %+v", item)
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
	if err := json.Unmarshal([]byte(resetBody), &request); err != nil {
		t.Fatalf("decode host status iterator request: %v", err)
	}
	hasDetails := false
	for _, field := range request.Fields {
		if field == "state_descr" {
			hasDetails = true
		}
	}
	if request.Mask != 16 || !hasDetails || len(request.Order) != len(request.Fields) {
		t.Fatalf("result state/details or stable order were not requested: %+v", request)
	}
	for i, field := range request.Fields {
		if request.Order[i].Type != "params" || request.Order[i].Value.Name != field || !request.Order[i].Value.Asc {
			t.Errorf("host result order[%d] = %+v, want ascending %q", i, request.Order[i], field)
		}
	}
	if count(peer.Calls(), "/api/v1.0/Tasks.ReleaseHostStatusIterator") != 1 {
		t.Fatal("host status iterator was not released")
	}
}

func TestWorkflowTaskHistoryValidatesTimeAndDoesNotReplayFailedRange(t *testing.T) {
	for _, tc := range []struct {
		name      string
		row       string
		failRange bool
		wantState string
		wantErr   bool
	}{
		{name: "event is not an inferred run", row: workflowTaskEvent, wantState: "failed"},
		{name: "missing event time", row: `{"type":"params","value":{"KLVSRV_ID":0,"hostname":"host-a","event_type":"KLPRCI_TaskState"}}`, wantErr: true},
		{name: "range failure is not replayed", row: workflowTaskEvent, failRange: true, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, peer := newWorkflowClient(t, workflowKey(t), nil, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
				return workflowEvidenceRoute(t, w, call, tc.row, tc.failRange)
			})
			defer closeAdapterClient(t, c)
			page, err := c.Tasks().History(context.Background(), "task-42", adapter.TaskHistoryQuery{
				From: "2026-12-29T04:30:00Z", Until: "2026-12-29T05:30:00Z", IncludeDetails: true,
			})
			if tc.wantErr {
				if err == nil || len(page.Items) != 0 || page.Returned != 0 {
					t.Fatalf("malformed or failed history returned page=%+v err=%v", page, err)
				}
			} else if err != nil || page.Scope != "events" || page.RunCorrelation != "unavailable" || len(page.Items) != 1 || page.Items[0].State != tc.wantState || page.Items[0].ID != "9007199254740993" || page.Items[0].Details != "installer failed" {
				t.Fatalf("event history=%+v err=%v", page, err)
			}
			if count(peer.Calls(), "/api/v1.0/Tasks.GetTaskHistory") != 1 || count(peer.Calls(), "/api/v1.0/EventProcessing.GetRecordRange") != 1 || count(peer.Calls(), "/api/v1.0/EventProcessing.ReleaseIterator") != 1 || count(peer.Calls(), "/api/v1.0/Session.StartSession") != 1 {
				t.Fatalf("history open/range/release/session calls = %d/%d/%d/%d", count(peer.Calls(), "/api/v1.0/Tasks.GetTaskHistory"), count(peer.Calls(), "/api/v1.0/EventProcessing.GetRecordRange"), count(peer.Calls(), "/api/v1.0/EventProcessing.ReleaseIterator"), count(peer.Calls(), "/api/v1.0/Session.StartSession"))
			}
		})
	}
}

func TestWorkflowDeviceHistoryRejectsReplacedAgentBeforeReadingEvents(t *testing.T) {
	key, _, refs := workflowIdentity(t, []searchFixtureRow{searchRow("host-a", "agent-old", 55, 0)})
	c, peer := newWorkflowClient(t, key, nil, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/HostGroup.GetHostInfo":
			writeResponse(t, w, workflowHostInfo("host-a", "agent-new", 55))
			return true
		default:
			return workflowEvidenceRoute(t, w, call, workflowTaskEvent, false)
		}
	})
	defer closeAdapterClient(t, c)
	page, err := c.Tasks().DeviceHistory(context.Background(), refs[0], adapter.TaskHistoryQuery{
		From: "2026-12-29T04:30:00Z", Until: "2026-12-29T05:30:00Z",
	})
	if !isWorkflowCode(err, adapter.ErrNotFound) || len(page.Items) != 0 || count(peer.Calls(), "/api/v1.0/EventProcessingFactory.CreateEventProcessing2") != 0 || count(peer.Calls(), "/api/v1.0/Tasks.GetTaskHistory") != 0 {
		t.Fatalf("replaced agent history leaked or read events: page=%+v err=%v calls=%v", page, err, peer.Calls())
	}
}

func TestWorkflowTaskHistoryIntervalIsHalfOpen(t *testing.T) {
	key := workflowKey(t)
	untilRow := strings.Replace(workflowTaskEvent, "2026-12-29T04:31:00Z", "2026-12-29T05:30:00Z", 1)
	for _, tc := range []struct {
		name string
		row  string
	}{
		{name: "exclusive upper bound", row: untilRow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, peer := newWorkflowClient(t, key, nil, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
				return workflowEvidenceRoute(t, w, call, tc.row, false)
			})
			defer closeAdapterClient(t, c)
			page, err := c.Tasks().History(context.Background(), "task-42", adapter.TaskHistoryQuery{
				From: "2026-12-29T04:30:00Z", Until: "2026-12-29T05:30:00Z",
			})
			if err == nil || len(page.Items) != 0 || count(peer.Calls(), "/api/v1.0/EventProcessing.ReleaseIterator") != 1 {
				t.Fatalf("upper-bound event was accepted: page=%+v err=%v", page, err)
			}
		})
	}
}
