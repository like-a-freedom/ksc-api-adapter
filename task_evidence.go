package kscapiadapter

import (
	"context"
	"strconv"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// TaskResultQuery selects one KSC host state, or all states if omitted.
type TaskResultQuery struct {
	PageRequest
	State          string `json:"state,omitempty"`
	IncludeDetails bool   `json:"include_details,omitempty"`
}

// TaskHistoryQuery selects events in the half-open interval [From, Until).
// Timestamps require whole seconds and an explicit zone.
type TaskHistoryQuery struct {
	PageRequest
	From           string `json:"from"`
	Until          string `json:"until"`
	IncludeDetails bool   `json:"include_details,omitempty"`
}

// TaskEvidence keeps current per-target results separate from event history.
// A task reference or event ID does not identify a particular execution.
type TaskEvidence[T any] struct {
	ListPage[T]
	Scope          string `json:"scope"`
	RunCorrelation string `json:"run_correlation"`
}

// TargetResult represents the latest task state reported by KSC for one target.
type TargetResult struct {
	RecordRef     *ResourceRef `json:"record_ref,omitempty"`
	DeviceName    string       `json:"device_name,omitempty"`
	Domain        string       `json:"domain,omitempty"`
	State         string       `json:"state"`
	StateCode     int          `json:"state_code"`
	Details       string       `json:"details,omitempty"`
	Attempts      *int         `json:"attempts,omitempty"`
	Percent       *int         `json:"completed_percent,omitempty"`
	StartedAt     *time.Time   `json:"started_at,omitempty"`
	FinishedAt    *time.Time   `json:"finished_at,omitempty"`
	SourceEventID string       `json:"source_event_id,omitempty"`
}

// TaskEvent is one event from KSC. The same numeric state has different
// meanings in execution and synchronization events.
type TaskEvent struct {
	ID           string       `json:"event_id,omitempty"`
	Type         string       `json:"event_type"`
	Time         time.Time    `json:"occurred_at"`
	State        string       `json:"state"`
	StateCode    *int         `json:"state_code,omitempty"`
	PreviousCode *int         `json:"previous_code,omitempty"`
	RecordRef    *ResourceRef `json:"record_ref,omitempty"`
	DeviceName   string       `json:"device_name,omitempty"`
	TaskName     string       `json:"task_name,omitempty"`
	Details      string       `json:"details,omitempty"`
}

var targetStates = map[int]string{1: "pending", 2: "running", 4: "succeeded", 8: "warning", 16: "failed", 32: "scheduled", 64: "paused"}

func hostMask(name string) (int, error) {
	if name == "" {
		return 127, nil
	}
	for code, label := range targetStates {
		if label == name {
			return code, nil
		}
	}
	return 0, apiError(ErrInvalidRequest, "unknown task result state", nil)
}

func eventState(kind string, code *int) string {
	if code != nil {
		switch kind {
		case kscapi.TaskSyncEvent:
			switch *code {
			case 1:
				return "modified"
			case 32:
				return "scheduled"
			}
		case kscapi.TaskExecutionEvent:
			switch *code {
			case 1:
				return "running"
			case 2:
				return "paused"
			case 3:
				return "failed"
			case 4:
				return "succeeded"
			}
		}
	}
	return "unknown"
}

func eventNumber(n *int64) string {
	if n == nil {
		return ""
	}
	return strconv.FormatInt(*n, 10)
}

func (c *Client) recordRef(host string) (*ResourceRef, error) {
	if host == "" {
		return nil, nil
	}
	ref, err := c.EncodeResourceRef(RefKindHostRecord, host)
	if err != nil {
		return nil, kscapi.ErrMalformedResponse
	}
	return &ref, nil
}

// Results reads one bounded page of the latest target statuses.
func (t *Tasks) Results(ctx context.Context, id string, q TaskResultQuery) (TaskEvidence[TargetResult], error) {
	var p TaskEvidence[TargetResult]
	if t == nil || t.client == nil {
		return p, configError("task operations require a configured client", nil)
	}
	if id == "" {
		return p, invalidReference()
	}
	limit, err := q.size(t.client)
	if err != nil {
		return p, err
	}
	mask, err := hostMask(q.State)
	if err != nil {
		return p, err
	}
	err = t.client.runExtOp(ctx, OpTaskResults, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		if _, e := t.currentGroup(ctx, b, OpTaskResults, id); e != nil {
			return e
		}
		window, e := t.client.native.TaskHostResults(ctx, b, id, mask, q.Offset, limit, q.IncludeDetails)
		if e != nil {
			return e
		}
		items := make([]TargetResult, 0, len(window.Rows))
		for _, row := range window.Rows {
			data, e := kscapi.DecodeHostResult(row)
			if e != nil {
				return e
			}
			state := targetStates[*data.State]
			if state == "" {
				state = "unknown"
			}
			if q.State != "" && state != q.State {
				return kscapi.ErrMalformedResponse
			}
			ref, e := t.client.recordRef(data.Host)
			if e != nil {
				return e
			}
			result := TargetResult{
				RecordRef: ref, DeviceName: data.Name, Domain: data.Domain,
				State: state, StateCode: *data.State, Attempts: data.Attempts,
				Percent: data.Percent, StartedAt: data.Start, FinishedAt: data.Finish,
				SourceEventID: eventNumber(data.EventID),
			}
			if q.IncludeDetails {
				result.Details = data.Details
			}
			items = append(items, result)
		}
		p = TaskEvidence[TargetResult]{ListPage: listPage(items, q.Offset, window), Scope: "latest_by_target", RunCorrelation: "unavailable"}
		return nil
	})
	if err != nil {
		return TaskEvidence[TargetResult]{}, upstreamError("could not read task results", err)
	}
	return p, nil
}

func (q TaskHistoryQuery) interval() (time.Time, time.Time, error) {
	start, first := time.Parse(time.RFC3339, q.From)
	end, last := time.Parse(time.RFC3339, q.Until)
	if first != nil || last != nil || !timestampSeconds.MatchString(q.From) || !timestampSeconds.MatchString(q.Until) || start.UTC().Year() < 1 || end.UTC().Year() > 9999 || !start.Before(end) {
		return time.Time{}, time.Time{}, apiError(ErrInvalidRequest, "expected a bounded interval with from before until", nil)
	}
	return start.UTC(), end.UTC(), nil
}

// History returns task events without assigning them to an inferred run.
func (t *Tasks) History(ctx context.Context, id string, q TaskHistoryQuery) (TaskEvidence[TaskEvent], error) {
	if id == "" {
		return TaskEvidence[TaskEvent]{}, invalidReference()
	}
	return t.taskEvents(ctx, id, nil, q)
}

// DeviceHistory rechecks the current agent before obtaining task transitions
// for this host record. Historical events can predate the current agent.
func (t *Tasks) DeviceHistory(ctx context.Context, ref DeviceRef, q TaskHistoryQuery) (TaskEvidence[TaskEvent], error) {
	return t.taskEvents(ctx, "", &ref, q)
}

func (t *Tasks) taskEvents(ctx context.Context, id string, device *DeviceRef, q TaskHistoryQuery) (TaskEvidence[TaskEvent], error) {
	var p TaskEvidence[TaskEvent]
	if t == nil || t.client == nil {
		return p, configError("task operations require a configured client", nil)
	}
	start, end, err := q.interval()
	if err != nil {
		return p, err
	}
	limit, err := q.size(t.client)
	if err != nil {
		return p, err
	}
	op := OpTaskEvents
	if device != nil {
		op = OpDeviceTaskEvents
	}
	c := t.client
	err = c.runExtOp(ctx, op, 0, func(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace) error {
		req := kscapi.TaskEventFilter{TaskID: id, From: start, Until: end, Details: q.IncludeDetails}
		if device != nil {
			host, e := c.resolveDevice(ctx, b, tr.ID, *device, op, ImpactRead)
			if e != nil {
				return e
			}
			req.Host = host.HostName
		} else if _, e := t.currentGroup(ctx, b, op, id); e != nil {
			return e
		}
		window, e := c.native.TaskEvents(ctx, b, req, q.Offset, limit)
		if e != nil {
			return e
		}
		items := make([]TaskEvent, 0, len(window.Rows))
		for _, row := range window.Rows {
			data, e := kscapi.DecodeTaskEvent(row, req)
			if e != nil {
				return e
			}
			if data.Group != nil && *data.Group >= 0 {
				if e = c.authorize(ctx, Intent{Operation: op, Impact: ImpactRead, TargetGeneration: c.generation, ResolvedGroupID: new(*data.Group)}); e != nil {
					return e
				}
			}
			ref, e := c.recordRef(data.Host)
			if e != nil {
				return e
			}
			item := TaskEvent{
				ID: eventNumber(data.ID), Time: data.Time, Type: data.EventType,
				State: eventState(data.EventType, data.State), StateCode: data.State, PreviousCode: data.Previous,
				RecordRef: ref, DeviceName: data.Name, TaskName: data.Task,
			}
			if q.IncludeDetails {
				item.Details = data.Description
			}
			items = append(items, item)
		}
		p = TaskEvidence[TaskEvent]{ListPage: listPage(items, q.Offset, window), Scope: "events", RunCorrelation: "unavailable"}
		return nil
	})
	if err != nil {
		return TaskEvidence[TaskEvent]{}, upstreamError("could not read task history", err)
	}
	return p, nil
}
