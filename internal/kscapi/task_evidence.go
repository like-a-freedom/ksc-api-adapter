package kscapi

import (
	"context"
	"encoding/json/jsontext"
	"time"
)

var taskHostRecords = recordSource{
	open: MethodTasksResetHostStatusIterEx, count: MethodTasksGetHostStatusCount,
	read: MethodTasksGetHostStatusRange, release: MethodTasksReleaseHostStatusIter,
	handle: "strHostIteratorId", container: "pParHostStatus", rows: AttrTaskStatuses, rangeCount: true,
}

type HostResult struct {
	Host, Name, Domain, Details string
	State, Attempts, Percent    *int
	Start, Finish               *time.Time
	EventID                     *int64
}

func (c *Client) TaskHostResults(ctx context.Context, b *Budget, id string, mask, offset, limit int, details bool) (RecordWindow, error) {
	fields := []string{"hostname", "hostdn", "domain_name", "state_code", "try_count", "start_time", "finish_time", "completed_percent", "src_event_id"}
	if details {
		fields = append(fields, "state_descr")
	}
	// The public rows have no dedicated host record ID, so use every returned
	// field after hostname to make tied host names deterministic.
	order := make([]HostStatusOrderField, 0, len(fields))
	for _, field := range fields {
		order = append(order, HostStatusOrderField{Name: field, Asc: true})
	}
	input, err := BuildTasksResetHostStatusIteratorExRequest(HostStatusIteratorRequest{
		TaskID: id, FieldsToReturn: fields, FieldsToOrder: order, HostStateMask: mask, Lifetime: 60,
	})
	if err != nil {
		return RecordWindow{}, err
	}
	return c.readRecords(ctx, b, taskHostRecords, input, offset, limit)
}

func DecodeHostResult(row map[string]jsontext.Value) (HostResult, error) {
	r := rowReader{values: row}
	data := HostResult{
		Host: r.text("hostname"), Name: r.text("hostdn"), Domain: r.text("domain_name"), Details: r.text("state_descr"),
		State: r.integer("state_code"), Attempts: r.integer("try_count"), Percent: r.integer("completed_percent"),
		Start: r.instant("start_time"), Finish: r.instant("finish_time"),
	}
	event, err := eventOptInt64(row["src_event_id"])
	if err != nil || r.err != nil || data.Host == "" && data.Name == "" || data.State == nil ||
		data.Attempts != nil && *data.Attempts < 0 || data.Percent != nil && (*data.Percent < 0 || *data.Percent > 100) {
		return HostResult{}, ErrMalformedResponse
	}
	data.EventID = event
	return data, nil
}

type TaskEventFilter struct {
	TaskID, Host string
	From, Until  time.Time
	Details      bool
}

type TaskEventRow struct {
	Host, Name, Task, EventType, Description string
	Time                                     time.Time
	ID                                       *int64
	Group, State, Previous                   *int
}

const (
	TaskExecutionEvent = "KLPRCI_TaskState"
	TaskSyncEvent      = "KLEVP_GroupTaskSyncState"
)

func (c *Client) TaskEvents(ctx context.Context, b *Budget, req TaskEventFilter, offset, limit int) (RecordWindow, error) {
	fields := []string{"event_db_id", "event_type", "rise_time", "task_display_name", "hostdn", "hostname", "group_id", "task_new_state", "task_old_state", "KLVSRV_ID"}
	if req.Details {
		fields = append(fields, "GNRL_EA_DESCRIPTION")
	}
	filter := map[string]any{
		"EVP_INCL_TASK_STATES": true, "EVP_INCLUDE_VS": false,
		"KLEVP_EVENT_RISE_TIME_LEAST":    map[string]any{"type": "datetime", "value": req.From.UTC().Format(time.RFC3339)},
		"KLEVP_EVENT_RISE_TIME_GREATEST": map[string]any{"type": "datetime", "value": req.Until.UTC().Format(time.RFC3339)},
	}
	source := recordSource{
		open: MethodTasksGetHistory, count: MethodEventProcGetRecordCount,
		read: MethodEventProcGetRecordRange, release: MethodEventProcReleaseIterator,
		handle: "strIteratorId", container: "pParamsEvents", rows: AttrEventRangeArray,
	}
	var input map[string]any
	var err error
	if req.TaskID != "" {
		input, err = BuildTasksGetHistoryRequest(TaskHistoryRequest{
			TaskID: req.TaskID, FieldsToReturn: fields, HostName: req.Host, Filter: filter,
			SortFields: []TaskHistorySort{{Name: "rise_time"}, {Name: "event_db_id"}},
		})
	} else {
		if req.Host == "" {
			return RecordWindow{}, ErrMalformedResponse
		}
		source.open = MethodEventProcCreate2
		filter["KLEVP_EVENT_HOST"] = req.Host
		filter["KLEVP_EVENT_GNRL_TYPES_ARRAY"] = []string{TaskExecutionEvent, TaskSyncEvent}
		input, err = BuildEventProcessingCreate2Request(filter, fields, []EventOrderField{{Name: "rise_time"}, {Name: "event_db_id"}}, 60, nil)
	}
	if err != nil {
		return RecordWindow{}, err
	}
	return c.readRecords(ctx, b, source, input, offset, limit)
}

func DecodeTaskEvent(row map[string]jsontext.Value, filter TaskEventFilter) (TaskEventRow, error) {
	r := rowReader{values: row}
	data := TaskEventRow{
		Host: r.text("hostname"), Name: r.text("hostdn"), Task: r.text("task_display_name"),
		EventType: r.text("event_type"), Group: r.integer("group_id"),
		State: r.integer("task_new_state"), Previous: r.integer("task_old_state"), Description: r.text("GNRL_EA_DESCRIPTION"),
	}
	dt := r.instant("rise_time")
	vs := r.integer("KLVSRV_ID")
	event, err := eventOptInt64(row["event_db_id"])
	if err != nil || r.err != nil || vs == nil || *vs != 0 || dt == nil || dt.Before(filter.From) || !dt.Before(filter.Until) || data.EventType == "" {
		return TaskEventRow{}, ErrMalformedResponse
	}
	if filter.Host != "" && data.Host != filter.Host {
		return TaskEventRow{}, ErrMalformedResponse
	}
	if filter.TaskID == "" && data.EventType != TaskExecutionEvent && data.EventType != TaskSyncEvent {
		return TaskEventRow{}, ErrMalformedResponse
	}
	data.Time = *dt
	data.ID = event
	return data, nil
}
