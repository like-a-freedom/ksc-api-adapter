package kscapiadapter

import (
	"context"
	jsontext "encoding/json/jsontext"
	"slices"
	"strings"

	kscapi "github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	telemetry "github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

func (t *Tasks) Get(ctx context.Context, taskID string) (kscapi.TaskSummary, error) {
	var out kscapi.TaskSummary
	err := t.client.runExtOp(ctx, OpGetTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		if _, err := t.currentGroup(ctx, b, OpGetTask, taskID); err != nil {
			return err
		}
		var rerr error
		out, rerr = t.client.native.GetTask(ctx, b, taskID)
		return rerr
	})
	if err != nil {
		return kscapi.TaskSummary{}, upstreamError("could not get task", err)
	}
	return out, nil
}

func (t *Tasks) Stats(ctx context.Context, taskID string) (kscapi.TaskStatistics, error) {
	var out kscapi.TaskStatistics
	err := t.client.runExtOp(ctx, OpGetTaskStats, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		if _, err := t.currentGroup(ctx, b, OpGetTaskStats, taskID); err != nil {
			return err
		}
		var rerr error
		out, rerr = t.client.native.GetTaskStatistics(ctx, b, taskID)
		return rerr
	})
	if err != nil {
		return kscapi.TaskStatistics{}, upstreamError("could not get task statistics", err)
	}
	return out, nil
}

// TaskControlCounters is the typed counter projection used to preview safe
// suspend, resume, and cancel operations without exposing native statistics.
type TaskControlCounters struct {
	Running           int64    `json:"running"`
	Paused            int64    `json:"paused"`
	Scheduled         int64    `json:"scheduled"`
	AvailableCounters []string `json:"available_counters"`
}

func (s TaskControlCounters) HasCounter(name string) bool {
	return slices.Contains(s.AvailableCounters, name)
}

// ControlCounters returns only the counters needed to establish an active
// task-control scope. Missing counters remain distinguishable from zero.
func (t *Tasks) ControlCounters(ctx context.Context, taskID string) (TaskControlCounters, error) {
	stats, err := t.Stats(ctx, taskID)
	if err != nil {
		return TaskControlCounters{}, err
	}
	return TaskControlCounters{
		Running: stats.Running, Paused: stats.Paused, Scheduled: stats.Scheduled,
		AvailableCounters: slices.Clone(stats.AvailableCounters),
	}, nil
}

func (t *Tasks) Run(ctx context.Context, taskID string) error {
	return t.client.runExtOp(ctx, OpRunTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.RunTask(ctx, b, taskID)
	})
}

func (t *Tasks) authorizeTaskControl(ctx context.Context, b *kscapi.Budget, operation Operation, taskID string) error {
	groupID, err := t.currentGroup(ctx, b, OpGetTask, taskID)
	if err != nil {
		return err
	}
	descriptor, ok := LookupDescriptor(operation)
	if !ok {
		return apiError(ErrInternalError, "task control operation is not registered", nil)
	}
	intent := Intent{Operation: operation, Impact: descriptor.Impact, TargetGeneration: t.client.generation}
	if groupID >= 0 {
		resolvedGroupID := int(groupID)
		intent.ResolvedGroupID = &resolvedGroupID
	}
	return t.client.authorize(ctx, intent)
}

func (t *Tasks) Suspend(ctx context.Context, taskID string) error {
	return t.client.runExtOp(ctx, OpSuspendTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		if err := t.authorizeTaskControl(ctx, b, OpSuspendTask, taskID); err != nil {
			return err
		}
		return t.client.native.SuspendTask(ctx, b, taskID)
	})
}

func (t *Tasks) Resume(ctx context.Context, taskID string) error {
	return t.client.runExtOp(ctx, OpResumeTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		if err := t.authorizeTaskControl(ctx, b, OpResumeTask, taskID); err != nil {
			return err
		}
		return t.client.native.ResumeTask(ctx, b, taskID)
	})
}

func (t *Tasks) Cancel(ctx context.Context, taskID string) error {
	return t.client.runExtOp(ctx, OpCancelTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		if err := t.authorizeTaskControl(ctx, b, OpCancelTask, taskID); err != nil {
			return err
		}
		return t.client.native.CancelTask(ctx, b, taskID)
	})
}

func (t *Tasks) Delete(ctx context.Context, taskID string) error {
	return t.client.runExtOp(ctx, OpDeleteTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.DeleteTask(ctx, b, taskID)
	})
}

func (t *Tasks) GroupID(ctx context.Context, taskID string) (int64, error) {
	var id int64
	err := t.client.runExtOp(ctx, OpGetTaskGroup, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		id, rerr = t.currentGroup(ctx, b, OpGetTaskGroup, taskID)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not get task group", err)
	}
	return id, nil
}

func (t *Tasks) currentGroup(ctx context.Context, b *kscapi.Budget, op Operation, taskID string) (int64, error) {
	id, err := t.client.native.GetTaskGroup(ctx, b, taskID)
	if err != nil {
		return 0, err
	}
	if id < -1 || int64(int(id)) != id {
		return 0, kscapi.ErrMalformedResponse
	}
	if id == -1 {
		return id, nil
	}
	groupID := int(id)
	if err := t.client.authorize(ctx, Intent{
		Operation: op, Impact: ImpactRead, TargetGeneration: t.client.generation, ResolvedGroupID: &groupID,
	}); err != nil {
		return 0, err
	}
	return id, nil
}

func (t *Tasks) Export(ctx context.Context, taskID string) ([]byte, error) {
	var out []byte
	err := t.client.runExtOp(ctx, OpExportTask, 1<<20, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.ExportTask(ctx, b, taskID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not export task", err)
	}
	return out, nil
}

// --- Policies ---

func (t *Tasks) RequestStatistics(ctx context.Context, taskIDs []string) error {
	return t.client.runExtOp(ctx, OpRequestTaskStatistics, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.RequestTaskStatistics(ctx, b, taskIDs)
	})
}

func (t *Tasks) GetByRevision(ctx context.Context, objID int64, revision int) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := t.client.runExtOp(ctx, OpGetTaskByRevision, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.GetTaskByRevision(ctx, b, objID, revision)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read task revision", err)
	}
	return out, nil
}

func (t *Tasks) RestoreFromRevision(ctx context.Context, objID int64, revision int) error {
	return t.client.runExtOp(ctx, OpRestoreTaskFromRevision, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.RestoreTaskFromRevision(ctx, b, objID, revision)
	})
}

func (t *Tasks) Import(ctx context.Context, blob []byte, extraData map[string]any) (kscapi.TaskImportResult, error) {
	var out kscapi.TaskImportResult
	err := t.client.runExtOp(ctx, OpImportTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.ImportTask(ctx, b, blob, extraData)
		return rerr
	})
	if err != nil {
		return kscapi.TaskImportResult{}, upstreamError("could not import task", err)
	}
	return out, nil
}

func (t *Tasks) CommitImport(ctx context.Context, importID string, commit bool) (string, error) {
	var out string
	err := t.client.runExtOp(ctx, OpCommitImportedTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.CommitImportedTask(ctx, b, importID, commit)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not commit imported task", err)
	}
	return out, nil
}

func (t *Tasks) GetHostTaskData(ctx context.Context, serverObjID, taskID string) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := t.client.runExtOp(ctx, OpGetHostTaskData, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.GetHostTaskData(ctx, b, serverObjID, taskID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read host task data", err)
	}
	return out, nil
}

func (t *Tasks) CreateHostTask(ctx context.Context, serverObjID string, data map[string]any) (string, error) {
	var out string
	err := t.client.runExtOp(ctx, OpCreateHostTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.AddHostTask(ctx, b, serverObjID, data)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not create host task", err)
	}
	return out, nil
}

func (t *Tasks) UpdateHostTask(ctx context.Context, serverObjID, taskID string, data map[string]any) error {
	return t.client.runExtOp(ctx, OpUpdateHostTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.UpdateHostTask(ctx, b, serverObjID, taskID, data)
	})
}

func (t *Tasks) DeleteHostTask(ctx context.Context, serverObjID, taskID string) error {
	return t.client.runExtOp(ctx, OpDeleteHostTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.DeleteHostTask(ctx, b, serverObjID, taskID)
	})
}

func (t *Tasks) SetHostTaskStartEvent(ctx context.Context, serverObjID, taskID string, data map[string]any) error {
	return t.client.runExtOp(ctx, OpSetHostTaskStartEvent, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.SetHostTaskStartEvent(ctx, b, serverObjID, taskID, data)
	})
}

func (t *Tasks) GetHostTaskStartEvent(ctx context.Context, serverObjID, taskID string) (kscapi.TaskStartEvent, error) {
	var out kscapi.TaskStartEvent
	err := t.client.runExtOp(ctx, OpGetHostTaskStartEvent, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.GetHostTaskStartEvent(ctx, b, serverObjID, taskID)
		return rerr
	})
	if err != nil {
		return kscapi.TaskStartEvent{}, upstreamError("could not read host task start event", err)
	}
	return out, nil
}

func (t *Tasks) Stats2(ctx context.Context, taskID string) (kscapi.TaskStatistics, error) {
	var out kscapi.TaskStatistics
	err := t.client.runExtOp(ctx, OpGetTaskStats2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		if _, err := t.currentGroup(ctx, b, OpGetTaskStats2, taskID); err != nil {
			return err
		}
		var rerr error
		out, rerr = t.client.native.GetTaskStatistics2(ctx, b, taskID)
		return rerr
	})
	if err != nil {
		return kscapi.TaskStatistics{}, upstreamError("could not get task statistics", err)
	}
	return out, nil
}

func (t *Tasks) HistoryIterator(ctx context.Context, req kscapi.TaskHistoryRequest) (string, error) {
	var out string
	err := t.client.runExtOp(ctx, OpGetTaskHistory, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.GetTaskHistoryIterator(ctx, b, req)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not read task history", err)
	}
	return out, nil
}

func (t *Tasks) GetData(ctx context.Context, taskID string) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := t.client.runExtOp(ctx, OpGetTaskData, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.GetTaskData(ctx, b, taskID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read task data", err)
	}
	return out, nil
}

func (t *Tasks) Create(ctx context.Context, data map[string]any) (string, error) {
	var out string
	err := t.client.runExtOp(ctx, OpCreateTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.AddTask(ctx, b, data)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not create task", err)
	}
	return out, nil
}

func (t *Tasks) Update(ctx context.Context, taskID string, data map[string]any) error {
	return t.client.runExtOp(ctx, OpUpdateTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.UpdateTask(ctx, b, taskID, data)
	})
}

func (t *Tasks) AddHost(ctx context.Context, taskID, hostName string) error {
	if strings.TrimSpace(hostName) == "" {
		return apiError(ErrInvalidRequest, "host_name is required", nil)
	}
	return t.client.runExtOp(ctx, OpAddHostToTask, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.AddHostToTask(ctx, b, taskID, hostName)
	})
}

func (t *Tasks) SetStartEvent(ctx context.Context, taskID string, data map[string]any) error {
	return t.client.runExtOp(ctx, OpSetTaskStartEvent, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.SetTaskStartEvent(ctx, b, taskID, data)
	})
}

func (t *Tasks) GetStartEvent(ctx context.Context, taskID string) (kscapi.TaskStartEvent, error) {
	var out kscapi.TaskStartEvent
	err := t.client.runExtOp(ctx, OpGetTaskStartEvent, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.GetTaskStartEvent(ctx, b, taskID)
		return rerr
	})
	if err != nil {
		return kscapi.TaskStartEvent{}, upstreamError("could not read task start event", err)
	}
	return out, nil
}

func (t *Tasks) ListForDevice(ctx context.Context, ref DeviceRef) ([]string, error) {
	if t == nil || t.client == nil {
		return nil, configError("task operations require a configured client", nil)
	}
	var out []string
	err := t.client.runExtOp(ctx, OpListDeviceTasks, 0, func(ctx context.Context, b *kscapi.Budget, trace *telemetry.Trace) error {
		row, err := t.client.resolveDevice(ctx, b, trace.ID, ref, OpListDeviceTasks, ImpactRead)
		if err != nil {
			return err
		}
		out, err = t.client.native.GetAllTasksOfHost(ctx, b, "", row.HostName)
		return err
	})
	if err != nil {
		return nil, upstreamError("could not list device tasks", err)
	}
	return out, nil
}

func (t *Tasks) ResolveID(ctx context.Context, prtsTaskID string) (string, error) {
	var out string
	err := t.client.runExtOp(ctx, OpResolveTaskID, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.ResolveTaskID(ctx, b, prtsTaskID)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not resolve task id", err)
	}
	return out, nil
}

func (t *Tasks) UpdateCredPasswords(ctx context.Context, req kscapi.UpdateCredPasswordsRequest) (string, error) {
	var out string
	err := t.client.runExtOp(ctx, OpUpdateCredPasswords, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.UpdateCredPasswords(ctx, b, req)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not update credential passwords", err)
	}
	return out, nil
}

func (t *Tasks) CancelCredUpdate(ctx context.Context, requestID string) error {
	return t.client.runExtOp(ctx, OpCancelCredUpdate, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.CancelUpdateCredPasswords(ctx, b, requestID)
	})
}

// RestoreTarget returns the current task that restoring a revision would overwrite.
// The immutable snapshot's own ETag cannot detect changes to the current task.
func (t *Tasks) RestoreTarget(ctx context.Context, objID int64, revision int) (kscapi.TaskSummary, error) {
	snapshot, err := t.GetByRevision(ctx, objID, revision)
	if err != nil {
		return kscapi.TaskSummary{}, err
	}
	id, ok := kscapi.RevisionTaskID(snapshot)
	if !ok {
		return kscapi.TaskSummary{}, apiError(ErrConflict, "revision does not identify a current task", nil)
	}
	current, err := t.Get(ctx, id)
	if err != nil {
		return kscapi.TaskSummary{}, err
	}
	if current.ID != id {
		return kscapi.TaskSummary{}, apiError(ErrConflict, "current task identity does not match the revision", nil)
	}
	return current, nil
}
