package kscapi

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestTaskHostResultsCarriesMaskRangeAndOptionalEvidence(t *testing.T) {
	var gotMask, gotStart, gotEnd int
	var detailsRequested bool
	var released string
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "task-session"),
		"Tasks.ResetHostIteratorForTaskStatusEx": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			var request struct {
				TaskID string   `json:"strTask"`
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
				t.Errorf("decode host iterator request: %v", err)
			}
			if request.TaskID != "task-public" {
				t.Errorf("task id = %q, want task-public", request.TaskID)
			}
			gotMask = request.Mask
			if len(request.Order) != len(request.Fields) || len(request.Order) == 0 ||
				request.Order[0].Type != "params" || request.Order[0].Value.Name != "hostname" || !request.Order[0].Value.Asc {
				t.Errorf("host status order = %#v, want every returned field sorted ascending from hostname", request.Order)
			}
			for i, field := range request.Fields {
				if i < len(request.Order) && request.Order[i].Value.Name != field {
					t.Errorf("order field %d = %q, want %q", i, request.Order[i].Value.Name, field)
				}
			}
			for _, field := range request.Fields {
				if field == "state_descr" {
					detailsRequested = true
				}
			}
			recordsWorkflowWrite(t, w, `{"strHostIteratorId":"host-status-iter"}`)
		},
		"Tasks.GetHostStatusRecordsCount": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{"PxgRetVal":4}`)
		},
		"Tasks.GetHostStatusRecordRange": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			var request struct {
				Start int `json:"nStart"`
				End   int `json:"nEnd"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode host status range request: %v", err)
			}
			gotStart, gotEnd = request.Start, request.End
			recordsWorkflowWrite(t, w, `{"PxgRetVal":3,"pParHostStatus":{"statuses":[{"type":"params","value":{"hostname":"client-1","hostdn":"Client One A","domain_name":"a","state_code":0,"src_event_id":0}},{"type":"params","value":{"hostname":"client-1","hostdn":"Client One B","domain_name":"b","state_code":1}},{"type":"params","value":{"hostname":"client-2","hostdn":"Client Two","state_code":2}}]}}`)
		},
		"Tasks.ReleaseHostStatusIterator": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			var request map[string]string
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode host iterator release request: %v", err)
			}
			released = request["strHostIteratorId"]
			recordsWorkflowWrite(t, w, `{}`)
		},
	}, nil)
	defer closeTransport(t, c)

	window, err := c.TaskHostResults(context.Background(), newBudget(), "task-public", 0x24, 1, 8, true)
	if err != nil {
		t.Fatalf("TaskHostResults: %v", err)
	}
	if window.Total != 4 || len(window.Rows) != 3 || window.CleanupErr != nil {
		t.Fatalf("window = total %d rows %d cleanup %v, want 4, 3, nil", window.Total, len(window.Rows), window.CleanupErr)
	}
	if gotMask != 0x24 || !detailsRequested {
		t.Errorf("request mask = %#x details = %v, want %#x and true", gotMask, detailsRequested, 0x24)
	}
	if gotStart != 1 || gotEnd != 3 {
		t.Errorf("status range = [%d,%d], want [1,3]", gotStart, gotEnd)
	}
	if released != "host-status-iter" {
		t.Errorf("released iterator = %q, want host-status-iter", released)
	}
	if got := countMethod(peer, "/Tasks.ReleaseHostStatusIterator"); got != 1 {
		t.Errorf("host iterator release calls = %d, want 1", got)
	}
	host, err := DecodeHostResult(window.Rows[0])
	if err != nil {
		t.Fatalf("DecodeHostResult: %v", err)
	}
	if host.Host != "client-1" || host.Name != "Client One A" || host.State == nil || *host.State != 0 {
		t.Errorf("decoded host = %+v, want state zero and the requested host", host)
	}
	secondHost, err := DecodeHostResult(window.Rows[1])
	if err != nil || secondHost.Host != host.Host || secondHost.Name != "Client One B" {
		t.Errorf("duplicate-host page rows = (%+v, %+v), %v", host, secondHost, err)
	}
	if host.EventID == nil || *host.EventID != 0 {
		t.Errorf("zero event id = %v, want a present zero", host.EventID)
	}
	if host.Attempts != nil || host.Start != nil || host.Finish != nil {
		t.Errorf("omitted optional result fields must remain nil: %+v", host)
	}
}

func TestTaskHostResultsRejectsMalformedEvidenceRows(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  string
	}{
		{name: "missing required state", row: `{"hostname":"client-1"}`},
		{name: "negative attempts", row: `{"hostname":"client-1","state_code":1,"try_count":-1}`},
		{name: "negative completion percent", row: `{"hostname":"client-1","state_code":1,"completed_percent":-1}`},
		{name: "completion percent above one hundred", row: `{"hostname":"client-1","state_code":1,"completed_percent":157}`},
		{name: "malformed event id", row: `{"hostname":"client-1","state_code":1,"src_event_id":"unknown"}`},
		{name: "no host identity", row: `{"state_code":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := taskEvidenceDecodeRow(t, tc.row)
			if _, err := DecodeHostResult(row); !errors.Is(err, ErrMalformedResponse) {
				t.Fatalf("DecodeHostResult error = %v, want malformed response", err)
			}
		})
	}

	row := taskEvidenceDecodeRow(t, `{"hostname":"client-1","state_code":0,"try_count":0,"src_event_id":null}`)
	got, err := DecodeHostResult(row)
	if err != nil {
		t.Fatalf("DecodeHostResult with omitted optional values: %v", err)
	}
	if got.State == nil || *got.State != 0 || got.Attempts == nil || *got.Attempts != 0 || got.EventID != nil {
		t.Errorf("zero and omitted values decoded as %+v", got)
	}
	if got.Percent != nil {
		t.Errorf("omitted completion percent = %d, want nil", *got.Percent)
	}
	zeroPercent := taskEvidenceDecodeRow(t, `{"hostname":"client-1","state_code":0,"completed_percent":0}`)
	withZeroPercent, err := DecodeHostResult(zeroPercent)
	if err != nil || withZeroPercent.Percent == nil || *withZeroPercent.Percent != 0 {
		t.Errorf("present zero completion percent = %+v, %v; want a present zero", withZeroPercent.Percent, err)
	}
}

func TestTaskHostResultsValidatesPresentNativeRangeCount(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want error
	}{
		{name: "matching", body: `{"PxgRetVal":1,"pParHostStatus":{"statuses":[{"hostname":"client-1","state_code":1}]}}`},
		{name: "missing remains optional", body: `{"pParHostStatus":{"statuses":[{"hostname":"client-1","state_code":1}]}}`},
		{name: "null remains absent", body: `{"PxgRetVal":null,"pParHostStatus":{"statuses":[{"hostname":"client-1","state_code":1}]}}`},
		{name: "negative", body: `{"PxgRetVal":-2,"pParHostStatus":{"statuses":[{"hostname":"client-1","state_code":1}]}}`, want: ErrMalformedResponse},
		{name: "zero conflicts with row", body: `{"PxgRetVal":0,"pParHostStatus":{"statuses":[{"hostname":"client-1","state_code":1}]}}`, want: ErrMalformedResponse},
		{name: "count conflicts with rows", body: `{"PxgRetVal":2,"pParHostStatus":{"statuses":[{"hostname":"client-1","state_code":1}]}}`, want: ErrMalformedResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := routesClient(t, map[string]ktest.HandlerFunc{
				"Session.StartSession": sessionStartHandler(t, "range-count-session"),
				"Tasks.ResetHostIteratorForTaskStatusEx": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
					recordsWorkflowWrite(t, w, `{"strHostIteratorId":"range-count-iter"}`)
				},
				"Tasks.GetHostStatusRecordsCount": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
					recordsWorkflowWrite(t, w, `{"PxgRetVal":1}`)
				},
				"Tasks.GetHostStatusRecordRange": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
					recordsWorkflowWrite(t, w, tc.body)
				},
				"Tasks.ReleaseHostStatusIterator": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
					recordsWorkflowWrite(t, w, `{}`)
				},
			}, nil)
			defer closeTransport(t, c)

			window, err := c.TaskHostResults(context.Background(), newBudget(), "task-public", 0x7f, 0, 1, false)
			if tc.want != nil {
				if !errors.Is(err, tc.want) {
					t.Fatalf("TaskHostResults error = %v, want %v", err, tc.want)
				}
				return
			}
			if err != nil || len(window.Rows) != 1 {
				t.Fatalf("TaskHostResults = %d rows, %v; want one row", len(window.Rows), err)
			}
		})
	}
}

func TestBuildTasksResetHostStatusIteratorExEncodesStableOrder(t *testing.T) {
	request, err := BuildTasksResetHostStatusIteratorExRequest(HostStatusIteratorRequest{
		TaskID: "task-public", Lifetime: 60,
		FieldsToReturn: []string{"hostname", "domain_name", "state_code"},
		FieldsToOrder: []HostStatusOrderField{
			{Name: "hostname", Asc: true},
			{Name: "domain_name", Asc: true},
			{Name: "state_code", Asc: true},
		},
	})
	if err != nil {
		t.Fatalf("BuildTasksResetHostStatusIteratorExRequest: %v", err)
	}
	order, ok := request["pFields2Order"].([]map[string]any)
	if !ok || len(order) != 3 {
		t.Fatalf("pFields2Order = %#v, want three typed entries", request["pFields2Order"])
	}
	for i, name := range []string{"hostname", "domain_name", "state_code"} {
		if order[i]["type"] != "params" {
			t.Errorf("order[%d].type = %#v, want params", i, order[i]["type"])
		}
		value, ok := order[i]["value"].(map[string]any)
		if !ok || value["Name"] != name || value["Asc"] != true {
			t.Errorf("order[%d].value = %#v, want ascending %q", i, order[i]["value"], name)
		}
	}
	if _, err := BuildTasksResetHostStatusIteratorExRequest(HostStatusIteratorRequest{
		TaskID: "task-public", Lifetime: 60, FieldsToOrder: []HostStatusOrderField{{Name: " "}},
	}); err == nil {
		t.Fatal("expected empty ordering field to fail")
	}
}

func TestTaskEventsUsesTaskHistoryBoundsAndDecodesEventEvidence(t *testing.T) {
	from := time.Date(2026, 12, 29, 12, 0, 0, 0, time.FixedZone("Moscow", 3*60*60))
	until := from.Add(2 * time.Hour)
	var gotFilter map[string]json.RawMessage
	var released string
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "event-session"),
		"Tasks.GetTaskHistory": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			var request struct {
				TaskID string                     `json:"strTask"`
				Host   string                     `json:"strHostName"`
				Filter map[string]json.RawMessage `json:"pFilter"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode task history request: %v", err)
			}
			if request.TaskID != "task-history" || request.Host != "client-9" {
				t.Errorf("history task=%q host=%q", request.TaskID, request.Host)
			}
			gotFilter = request.Filter
			recordsWorkflowWrite(t, w, `{"strIteratorId":"history-iter"}`)
		},
		"EventProcessing.GetRecordCount": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{"PxgRetVal":1}`)
		},
		"EventProcessing.GetRecordRange": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{"pParamsEvents":{"KLEVP_EVENT_RANGE_ARRAY":[{"type":"params","value":{"event_db_id":0,"event_type":"KLPRCI_TaskState","rise_time":{"type":"datetime","value":"2026-12-29T09:00:00Z"},"task_display_name":"Weekly scan","hostdn":"Client Nine","hostname":"client-9","group_id":0,"task_new_state":0,"task_old_state":1,"KLVSRV_ID":0,"GNRL_EA_DESCRIPTION":"Started"}}]}}`)
		},
		"EventProcessing.ReleaseIterator": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			var request map[string]string
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode history release request: %v", err)
			}
			released = request["strIteratorId"]
			recordsWorkflowWrite(t, w, `{}`)
		},
	}, nil)
	defer closeTransport(t, c)

	filter := TaskEventFilter{TaskID: "task-history", Host: "client-9", From: from, Until: until, Details: true}
	window, err := c.TaskEvents(context.Background(), newBudget(), filter, 0, 10)
	if err != nil {
		t.Fatalf("TaskEvents: %v", err)
	}
	if window.Total != 1 || len(window.Rows) != 1 || window.CleanupErr != nil {
		t.Fatalf("window = total %d rows %d cleanup %v", window.Total, len(window.Rows), window.CleanupErr)
	}
	var lower, upper struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(gotFilter["KLEVP_EVENT_RISE_TIME_LEAST"], &lower); err != nil {
		t.Fatalf("decode lower time filter: %v", err)
	}
	if err := json.Unmarshal(gotFilter["KLEVP_EVENT_RISE_TIME_GREATEST"], &upper); err != nil {
		t.Fatalf("decode upper time filter: %v", err)
	}
	if lower.Value != "2026-12-29T09:00:00Z" || upper.Value != "2026-12-29T11:00:00Z" {
		t.Errorf("history bounds = [%q,%q], want UTC [09:00,11:00]", lower.Value, upper.Value)
	}
	if released != "history-iter" {
		t.Errorf("released iterator = %q, want history-iter", released)
	}
	event, err := DecodeTaskEvent(window.Rows[0], filter)
	if err != nil {
		t.Fatalf("DecodeTaskEvent: %v", err)
	}
	if event.EventType != TaskExecutionEvent || event.Host != "client-9" || event.Description != "Started" || !event.Time.Equal(from) {
		t.Errorf("decoded task event = %+v", event)
	}
	if event.ID == nil || *event.ID != 0 || event.Group == nil || *event.Group != 0 || event.State == nil || *event.State != 0 {
		t.Errorf("zero event identifiers or state were lost: %+v", event)
	}
	if event.Previous == nil || *event.Previous != 1 {
		t.Errorf("previous state = %v, want 1", event.Previous)
	}
	if got := countMethod(peer, "/Tasks.GetTaskHistory"); got != 1 || countMethod(peer, "/EventProcessingFactory.CreateEventProcessing2") != 0 {
		t.Errorf("history source calls task=%d host-event=%d", got, countMethod(peer, "/EventProcessingFactory.CreateEventProcessing2"))
	}
}

func TestTaskEventsUsesHostEventSourceAndValidatesSourceAndTimeWindow(t *testing.T) {
	from := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	until := from.Add(time.Hour)
	var gotFilter map[string]json.RawMessage
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "event-session"),
		"EventProcessingFactory.CreateEventProcessing2": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			var request struct {
				Filter map[string]json.RawMessage `json:"pFilter"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode host event request: %v", err)
			}
			gotFilter = request.Filter
			recordsWorkflowWrite(t, w, `{"strIteratorId":"host-event-iter"}`)
		},
		"EventProcessing.GetRecordCount": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{"PxgRetVal":1}`)
		},
		"EventProcessing.GetRecordRange": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{"pParamsEvents":{"KLEVP_EVENT_RANGE_ARRAY":[{"type":"params","value":{"event_db_id":null,"event_type":"KLEVP_GroupTaskSyncState","rise_time":{"type":"datetime","value":"2026-12-29T09:00:00Z"},"hostname":"client-2","hostdn":"Client Two","KLVSRV_ID":0,"group_id":0,"task_new_state":0}}]}}`)
		},
		"EventProcessing.ReleaseIterator": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			recordsWorkflowWrite(t, w, `{}`)
		},
	}, nil)
	defer closeTransport(t, c)

	filter := TaskEventFilter{Host: "client-2", From: from, Until: until}
	window, err := c.TaskEvents(context.Background(), newBudget(), filter, 0, 1)
	if err != nil {
		t.Fatalf("TaskEvents host history: %v", err)
	}
	if len(window.Rows) != 1 || window.CleanupErr != nil {
		t.Fatalf("window rows=%d cleanup=%v", len(window.Rows), window.CleanupErr)
	}
	var host string
	if err := json.Unmarshal(gotFilter["KLEVP_EVENT_HOST"], &host); err != nil || host != "client-2" {
		t.Errorf("host event filter = %q err=%v", host, err)
	}
	var eventTypes []string
	if err := json.Unmarshal(gotFilter["KLEVP_EVENT_GNRL_TYPES_ARRAY"], &eventTypes); err != nil {
		t.Fatalf("decode event source filter: %v", err)
	}
	if len(eventTypes) != 2 || eventTypes[0] != TaskExecutionEvent || eventTypes[1] != TaskSyncEvent {
		t.Errorf("event source types = %v, want execution and sync state", eventTypes)
	}
	event, err := DecodeTaskEvent(window.Rows[0], filter)
	if err != nil {
		t.Fatalf("DecodeTaskEvent: %v", err)
	}
	if event.EventType != TaskSyncEvent || event.ID != nil || event.State == nil || *event.State != 0 {
		t.Errorf("optional zero and missing event id decoded as %+v", event)
	}
	if countMethod(peer, "/EventProcessingFactory.CreateEventProcessing2") != 1 || countMethod(peer, "/Tasks.GetTaskHistory") != 0 {
		t.Errorf("wrong event source used: Create2=%d task history=%d", countMethod(peer, "/EventProcessingFactory.CreateEventProcessing2"), countMethod(peer, "/Tasks.GetTaskHistory"))
	}
}

func TestDecodeTaskEventRejectsOutOfWindowAndNonconformingEvidence(t *testing.T) {
	from := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	until := from.Add(time.Hour)
	filter := TaskEventFilter{Host: "client-2", From: from, Until: until}
	valid := `{"event_db_id":0,"event_type":"KLPRCI_TaskState","rise_time":{"type":"datetime","value":"2026-12-29T09:00:00Z"},"hostname":"client-2","KLVSRV_ID":0,"group_id":0,"task_new_state":0}`
	for _, tc := range []struct {
		name   string
		filter TaskEventFilter
		row    string
	}{
		{name: "before lower bound", filter: filter, row: `{"event_type":"KLPRCI_TaskState","rise_time":{"type":"datetime","value":"2026-12-29T08:59:59Z"},"hostname":"client-2","KLVSRV_ID":0}`},
		{name: "upper bound is exclusive", filter: filter, row: `{"event_type":"KLPRCI_TaskState","rise_time":{"type":"datetime","value":"2026-12-29T10:00:00Z"},"hostname":"client-2","KLVSRV_ID":0}`},
		{name: "wrong host", filter: filter, row: `{"event_type":"KLPRCI_TaskState","rise_time":{"type":"datetime","value":"2026-12-29T09:30:00Z"},"hostname":"other-client","KLVSRV_ID":0}`},
		{name: "missing event server source", filter: filter, row: `{"event_type":"KLPRCI_TaskState","rise_time":{"type":"datetime","value":"2026-12-29T09:30:00Z"},"hostname":"client-2"}`},
		{name: "virtual server source", filter: filter, row: `{"event_type":"KLPRCI_TaskState","rise_time":{"type":"datetime","value":"2026-12-29T09:30:00Z"},"hostname":"client-2","KLVSRV_ID":1}`},
		{name: "unsupported host event source", filter: filter, row: `{"event_type":"KLSRV_EV_LICENSE","rise_time":{"type":"datetime","value":"2026-12-29T09:30:00Z"},"hostname":"client-2","KLVSRV_ID":0}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeTaskEvent(taskEvidenceDecodeRow(t, tc.row), tc.filter); !errors.Is(err, ErrMalformedResponse) {
				t.Fatalf("DecodeTaskEvent error = %v, want malformed response", err)
			}
		})
	}
	if _, err := DecodeTaskEvent(taskEvidenceDecodeRow(t, valid), filter); err != nil {
		t.Errorf("valid lower-bound event rejected: %v", err)
	}
}

func TestTaskEventsRequiresHostWhenTaskIDIsAbsent(t *testing.T) {
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "event-session"),
	}, nil)
	defer closeTransport(t, c)

	_, err := c.TaskEvents(context.Background(), newBudget(), TaskEventFilter{}, 0, 10)
	if !errors.Is(err, ErrMalformedResponse) {
		t.Fatalf("TaskEvents error = %v, want malformed request", err)
	}
	if calls := peer.Calls(); len(calls) != 0 {
		t.Errorf("invalid event search made %d RPCs", len(calls))
	}
}

func taskEvidenceDecodeRow(t *testing.T, raw string) map[string]jsontext.Value {
	t.Helper()
	var row map[string]jsontext.Value
	if err := json.Unmarshal([]byte(raw), &row); err != nil {
		t.Fatalf("decode test evidence row: %v", err)
	}
	return row
}
