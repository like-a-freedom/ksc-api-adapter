package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func (h *Handler) serveTaskSearch(w *responseWriter, r *http.Request, requestID string) {
	var input adapter.TaskSearch
	if !h.decodeQuery(w, r, requestID, &input) {
		return
	}
	h.servePage(w, r, requestID, func(ctx context.Context) (any, error) { return h.client.Tasks().Search(ctx, input) })
}

func (h *Handler) serveTaskGet(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadByStrRefETag(w, r, requestID, "/v1/tasks/{ref}", adapter.RefKindTask, func(ctx context.Context, id string) (any, error) {
		return h.client.Tasks().Get(ctx, id)
	}, true)
}

func (h *Handler) serveTaskStats(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadByStrRef(w, r, requestID, "/v1/tasks/{ref}/stats", adapter.RefKindTask, func(ctx context.Context, id string) (any, error) {
		return h.client.Tasks().Stats(ctx, id)
	})
}

func (h *Handler) serveTaskExport(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadByStrRef(w, r, requestID, "/v1/tasks/{ref}/export", adapter.RefKindTask, func(ctx context.Context, id string) (any, error) {
		blob, err := h.client.Tasks().Export(ctx, id)
		if err != nil {
			return nil, err
		}
		return map[string]any{"size_bytes": len(blob)}, nil
	})
}

func (h *Handler) serveTaskRun(w *responseWriter, r *http.Request, requestID string) {
	h.serveActionByStrRef(w, r, requestID, "/v1/tasks/{ref}/run", "runTask", adapter.RefKindTask, http.StatusAccepted, h.client.Tasks().Run)
}

func (h *Handler) serveTaskSuspend(w *responseWriter, r *http.Request, requestID string) {
	h.serveTaskControl(w, r, requestID, "suspend", "suspendTask", h.client.Tasks().Suspend)
}

func (h *Handler) serveTaskResume(w *responseWriter, r *http.Request, requestID string) {
	h.serveTaskControl(w, r, requestID, "resume", "resumeTask", h.client.Tasks().Resume)
}

func (h *Handler) serveTaskCancel(w *responseWriter, r *http.Request, requestID string) {
	h.serveTaskControl(w, r, requestID, "cancel", "cancelTask", h.client.Tasks().Cancel)
}

func (h *Handler) serveTaskControl(w *responseWriter, r *http.Request, requestID, action, openAPIID string, mutate func(context.Context, string) error) {
	pattern := "/v1/tasks/{ref}/" + action
	resolve := func(ctx context.Context) (any, adapter.ETag, error) {
		id, ok := pathRef(pattern, r.URL.Path)
		if !ok {
			return nil, adapter.ETag{}, &adapter.Error{Code: adapter.ErrNotFound, Message: "resource not found"}
		}
		taskID, valid := h.client.VerifyResourceRef(id, adapter.RefKindTask)
		if !valid {
			return nil, adapter.ETag{}, &adapter.Error{Code: adapter.ErrNotFound, Message: "resource not found"}
		}
		current, tag, err := h.readTaskControlConfiguration(ctx, taskID)
		return current, tag, err
	}
	expectedHeader := r.Header.Get("If-Match")
	check := func(ctx context.Context, id string) error {
		_, currentTag, err := h.readTaskControlConfiguration(ctx, id)
		if err != nil {
			return err
		}
		expected, parseErr := adapter.ParseStrongETag(expectedHeader)
		if parseErr != nil || !expected.Equal(currentTag) {
			return &adapter.Error{Code: adapter.ErrPreconditionFailed, Message: "task configuration changed since preview"}
		}
		stats, err := h.client.Tasks().ControlCounters(ctx, id)
		if err != nil {
			return err
		}
		return taskControlStateError(stats, action)
	}
	h.serveActionByStrRefResolveAndCheck(w, r, requestID, pattern, openAPIID, adapter.RefKindTask, http.StatusOK, resolve, check, mutate)
}

func (h *Handler) serveTaskControlPreview(w *responseWriter, r *http.Request, requestID, pattern, openAPIID, action string) {
	raw, ok := pathRef(pattern, r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	id, ok := h.client.VerifyResourceRef(raw, adapter.RefKindTask)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	current, tag, stats, err := h.readTaskControlSnapshot(r.Context(), id)
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	for _, name := range []string{"Running", "Paused", "Scheduled"} {
		if stats.HasCounter(name) {
			current[strings.ToLower(name)+"_instances"] = statsCounter(stats, name)
		}
	}
	count, stateErr := taskControlAffected(stats, action)
	var proposed any
	var risks []adapter.RiskItem
	if stateErr == nil {
		proposed = map[string]any{"ref": raw, "action": action}
	} else {
		var apiErr *adapter.Error
		message := "KSC did not confirm an eligible task instance"
		code := "task_control_state_unconfirmed"
		if errors.As(stateErr, &apiErr) {
			message = apiErr.Message
			if action == "cancel" && stats.HasCounter("Scheduled") && stats.Scheduled > 0 && (!stats.HasCounter("Running") || stats.Running == 0) && (!stats.HasCounter("Paused") || stats.Paused == 0) {
				code = "scheduled_count_not_a_live_instance"
				message = "the aggregate Scheduled counter does not confirm a live running or paused instance"
			}
		}
		risks = append(risks, adapter.RiskItem{Code: code, Message: message})
	}
	unknowns := []string{"endpoint_application_not_verified_by_preview"}
	desc, _ := adapter.LookupDescriptorByOpenAPIID(openAPIID)
	h.writePreviewCtx(r.Context(), w, requestID, desc, tag.HeaderValue(), current, proposed, &count, risks, unknowns)
}

func statsCounter(stats adapter.TaskControlCounters, name string) int64 {
	switch name {
	case "Running":
		return stats.Running
	case "Paused":
		return stats.Paused
	case "Scheduled":
		return stats.Scheduled
	default:
		return 0
	}
}

func taskControlStateError(stats adapter.TaskControlCounters, action string) error {
	_, err := taskControlAffected(stats, action)
	return err
}

func taskControlAffected(stats adapter.TaskControlCounters, action string) (int, error) {
	switch action {
	case "suspend":
		if !stats.HasCounter("Running") || stats.Running <= 0 {
			return 0, &adapter.Error{Code: adapter.ErrConflict, Message: "task has no confirmed running instances"}
		}
		return taskControlCount(stats.Running)
	case "resume":
		if !stats.HasCounter("Paused") || stats.Paused <= 0 {
			return 0, &adapter.Error{Code: adapter.ErrConflict, Message: "task has no confirmed paused instances"}
		}
		return taskControlCount(stats.Paused)
	case "cancel":
		if !stats.HasCounter("Running") || !stats.HasCounter("Paused") {
			return 0, &adapter.Error{Code: adapter.ErrConflict, Message: "task running and paused counters are not both available"}
		}
		if stats.Running <= 0 && stats.Paused <= 0 {
			return 0, &adapter.Error{Code: adapter.ErrConflict, Message: "task has no confirmed running or paused instances"}
		}
		return taskControlCount(stats.Running, stats.Paused)
	default:
		return 0, &adapter.Error{Code: adapter.ErrInvalidRequest, Message: "unsupported task control"}
	}
}

func taskControlCount(values ...int64) (int, error) {
	maxInt := int64(^uint(0) >> 1)
	var total int64
	for _, value := range values {
		if value < 0 || value > maxInt-total {
			return 0, &adapter.Error{Code: adapter.ErrConflict, Message: "task instance count exceeds the supported control scope"}
		}
		total += value
	}
	return int(total), nil
}

func (h *Handler) readTaskControlSnapshot(ctx context.Context, id string) (map[string]any, adapter.ETag, adapter.TaskControlCounters, error) {
	current, tag, err := h.readTaskControlConfiguration(ctx, id)
	if err != nil {
		return nil, adapter.ETag{}, adapter.TaskControlCounters{}, err
	}
	stats, err := h.client.Tasks().ControlCounters(ctx, id)
	if err != nil {
		return nil, adapter.ETag{}, adapter.TaskControlCounters{}, err
	}
	return current, tag, stats, nil
}

func (h *Handler) readTaskControlConfiguration(ctx context.Context, id string) (map[string]any, adapter.ETag, error) {
	task, err := h.client.Tasks().Get(ctx, id)
	if err != nil {
		return nil, adapter.ETag{}, err
	}
	data, err := h.client.Tasks().GetData(ctx, id)
	if err != nil {
		return nil, adapter.ETag{}, err
	}
	event, err := h.client.Tasks().GetStartEvent(ctx, id)
	if err != nil {
		return nil, adapter.ETag{}, err
	}
	config := struct {
		Task  any
		Data  any
		Event any
	}{task, data, event}
	tag, err := adapter.NewFingerprintETag(config)
	if err != nil {
		return nil, adapter.ETag{}, &adapter.Error{Code: adapter.ErrInternalError, Message: "could not fingerprint task control configuration", Err: err}
	}
	current := map[string]any{}
	if task.DisplayName != "" {
		current["name"] = task.DisplayName
	}
	if task.Name != "" {
		current["task_type"] = task.Name
	}
	if task.ProductName != "" {
		current["product"] = task.ProductName
	}
	if task.Version != "" {
		current["product_version"] = task.Version
	}
	return current, tag, nil
}

func (h *Handler) serveTaskDelete(w *responseWriter, r *http.Request, requestID string) {
	h.serveActionByStrRef(w, r, requestID, "/v1/tasks/{ref}", "deleteTask", adapter.RefKindTask, http.StatusOK, h.client.Tasks().Delete)
}

// --- Policy handlers ---

func (h *Handler) serveTaskStats2(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadByStrRef(w, r, requestID, "/v1/tasks/{ref}/stats2", adapter.RefKindTask, func(ctx context.Context, id string) (any, error) {
		return h.client.Tasks().Stats2(ctx, id)
	})
}

func (h *Handler) serveTaskHistory(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/tasks/{ref}/history-iterator", r.URL.Path)
	id, ok := h.client.VerifyResourceRef(raw, adapter.RefKindTask)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	it, err := h.client.Tasks().HistoryIterator(r.Context(), adapter.TaskHistoryRequest{TaskID: id})
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	h.writeJSONResult(w, requestID, http.StatusOK, map[string]any{"iterator": it})
}

func (h *Handler) serveTaskDataGet(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadByStrRef(w, r, requestID, "/v1/tasks/{ref}/data", adapter.RefKindTask, func(ctx context.Context, id string) (any, error) {
		return h.client.Tasks().GetData(ctx, id)
	})
}

func (h *Handler) serveTaskGetStartEvent(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadByStrRef(w, r, requestID, "/v1/tasks/{ref}/start-event", adapter.RefKindTask, func(ctx context.Context, id string) (any, error) {
		return h.client.Tasks().GetStartEvent(ctx, id)
	})
}

func (h *Handler) serveTaskCreate(w *responseWriter, r *http.Request, requestID string) {
	var body dataBody
	h.serveWriteBody(w, r, requestID, "createTask", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		id, err := h.client.Tasks().Create(ctx, body.Data)
		if err != nil {
			return nil, 0, err
		}
		ref, rerr := h.client.EncodeResourceRef(adapter.RefKindTask, id)
		if rerr != nil {
			return nil, 0, rerr
		}
		return map[string]any{"id": id, "ref": ref.String()}, http.StatusCreated, nil
	})
}

func (h *Handler) serveTaskUpdate(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/tasks/{ref}", r.URL.Path)
	var body dataBody
	desc, _ := adapter.LookupDescriptorByOpenAPIID("updateTask")
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	executeWritePipeline(w, r, requestID, raw, WritePipelineConfig{
		TargetGeneration: h.client.TargetGeneration(), KSCAccount: h.kscAccount,
		Descriptor: desc, Policy: h.policy, AuditSink: h.auditSink, Logger: h.logger,
		VerifyMAC: func(ref string) bool {
			_, ok := h.client.VerifyResourceRef(ref, adapter.RefKindTask)
			return ok
		},
		Resolve: func(ctx context.Context, ref string) (adapter.ETag, error) {
			id, ok := h.client.VerifyResourceRef(ref, adapter.RefKindTask)
			if !ok {
				return adapter.ETag{}, &adapter.Error{Code: adapter.ErrNotFound, Message: "resource not found"}
			}
			_, tag, err := h.resolveTaskETag(ctx, id)
			return tag, err
		},
		MutateAny: func(ctx context.Context, _ time.Duration) (any, string, adapter.Outcome, adapter.Guarantee, *adapter.ReconcileHint, int, error) {
			id, ok := h.client.VerifyResourceRef(raw, adapter.RefKindTask)
			if !ok {
				return nil, "", "", "", nil, 0, &adapter.Error{Code: adapter.ErrNotFound, Message: "resource not found"}
			}
			if err := h.client.Tasks().Update(ctx, id, body.Data); err != nil {
				return nil, "", "", "", nil, 0, err
			}
			return map[string]any{"updated": true}, "", adapter.OutcomeSucceeded, adapter.GuaranteeAccepted, nil, http.StatusOK, nil
		},
	})
}

func (h *Handler) serveTaskSetStartEvent(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/tasks/{ref}/start-event", r.URL.Path)
	id, ok := h.client.VerifyResourceRef(raw, adapter.RefKindTask)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body dataBody
	h.serveWriteBody(w, r, requestID, "setTaskStartEvent", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		if err := h.client.Tasks().SetStartEvent(ctx, id, body.Data); err != nil {
			return nil, 0, err
		}
		return map[string]any{"updated": true}, http.StatusOK, nil
	})
}

func (h *Handler) serveTaskResolve(w *responseWriter, r *http.Request, requestID string) {
	var body taskResolveBody
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	id, err := h.client.Tasks().ResolveID(r.Context(), body.PrtsTaskID)
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	ref, err := h.client.EncodeResourceRef(adapter.RefKindTask, id)
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	h.writeJSONResult(w, requestID, http.StatusOK, map[string]any{"task_id": id, "ref": ref})
}

func (h *Handler) serveTaskStatisticsRequest(w *responseWriter, r *http.Request, requestID string) {
	var body taskStatsRequestBody
	h.serveWriteBody(w, r, requestID, "requestTaskStatistics", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		if err := h.client.Tasks().RequestStatistics(ctx, body.TaskIDs); err != nil {
			return nil, 0, err
		}
		return map[string]any{"requested": len(body.TaskIDs)}, http.StatusAccepted, nil
	})
}

func (h *Handler) serveTaskCredUpdate(w *responseWriter, r *http.Request, requestID string) {
	var body credUpdateBody
	h.serveWriteBody(w, r, requestID, "updateTaskCredPasswords", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		req := adapter.UpdateCredPasswordsRequest{User: body.User, NewPassword: body.NewPassword, OldPassword: body.OldPassword}
		for _, a := range body.Actions {
			req.Actions = append(req.Actions, adapter.CredUpdateAction{TaskID: a.TaskID, Action: a.Action})
		}
		id, err := h.client.Tasks().UpdateCredPasswords(ctx, req)
		if err != nil {
			return nil, 0, err
		}
		return map[string]any{"request_id": id}, http.StatusAccepted, nil
	})
}

func (h *Handler) serveTaskCredCancel(w *responseWriter, r *http.Request, requestID string) {
	var body requestIDBody
	h.serveWriteBody(w, r, requestID, "cancelTaskCredUpdate", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		if err := h.client.Tasks().CancelCredUpdate(ctx, body.RequestID); err != nil {
			return nil, 0, err
		}
		return map[string]any{"cancelled": true}, http.StatusOK, nil
	})
}

// --- Revisions & import ---

func (h *Handler) serveTaskByRevision(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/tasks/revisions/{ref}", r.URL.Path)
	objID, rev, ok := parseRevisionRef(raw)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	h.serveVersionedRead(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Tasks().GetByRevision(ctx, objID, rev)
	})
}

func (h *Handler) serveTaskRestoreRevision(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/tasks/revisions/{ref}/restore", r.URL.Path)
	objID, rev, ok := parseRevisionRef(raw)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	h.serveResolvedWriteBody(w, r, requestID, "restoreTaskFromRevision", func() bool { return true }, func(ctx context.Context) (any, error) { return h.client.Tasks().RestoreTarget(ctx, objID, rev) }, func(ctx context.Context) (any, int, error) {
		if err := h.client.Tasks().RestoreFromRevision(ctx, objID, rev); err != nil {
			return nil, 0, err
		}
		return map[string]any{"restored": true}, http.StatusOK, nil
	})
}

func (h *Handler) serveTaskImport(w *responseWriter, r *http.Request, requestID string) {
	var body taskImportBody
	h.serveWriteBody(w, r, requestID, "importTask", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		blob, err := base64.StdEncoding.DecodeString(body.BlobB64)
		if err != nil {
			return nil, 0, &adapter.Error{Code: adapter.ErrInvalidRequest, Message: "blob_base64 must be valid base64"}
		}
		res, err := h.client.Tasks().Import(ctx, blob, body.ExtraData)
		if err != nil {
			return nil, 0, err
		}
		return map[string]any{"import_id": res.ImportID}, http.StatusCreated, nil
	})
}

func (h *Handler) serveTaskImportCommit(w *responseWriter, r *http.Request, requestID string) {
	var body taskImportCommitBody
	h.serveWriteBody(w, r, requestID, "commitImportedTask", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		id, err := h.client.Tasks().CommitImport(ctx, body.ImportID, body.Commit)
		if err != nil {
			return nil, 0, err
		}
		return map[string]any{"task_id": id}, http.StatusOK, nil
	})
}

func tasksRoutes() []route {
	return []route{
		// Tasks
		{method: http.MethodPost, path: "/v1/tasks/{ref}/results", operationID: "listTaskResults", serve: (*Handler).serveTaskResults},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/history", operationID: "listTaskEvents", serve: (*Handler).serveTaskEvents},
		{method: http.MethodPost, path: "/v1/devices/{ref}/task-history", operationID: "listDeviceTaskEvents", serve: (*Handler).serveDeviceTaskEvents},
		{method: http.MethodPost, path: "/v1/tasks/search", operationID: "searchTasks", serve: (*Handler).serveTaskSearch},
		{method: http.MethodGet, path: "/v1/tasks/{ref}", operationID: "getTask", serve: (*Handler).serveTaskGet},
		{method: http.MethodGet, path: "/v1/tasks/{ref}/deployment", operationID: "getTaskDeployment", serve: (*Handler).serveTaskDeployment},
		{method: http.MethodGet, path: "/v1/packages/{ref}/deployment", operationID: "getDeploymentPackage", serve: (*Handler).serveDeploymentPackage},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/deployment/run/preview", operationID: "previewRunDeploymentTask", serve: (*Handler).serveDeploymentRunPreview},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/deployment/run", operationID: "runDeploymentTask", serve: (*Handler).serveDeploymentRun},
		{method: http.MethodGet, path: "/v1/tasks/{ref}/stats", operationID: "getTaskStats", serve: (*Handler).serveTaskStats},
		{method: http.MethodGet, path: "/v1/tasks/{ref}/group", operationID: "getTaskGroup", serve: (*Handler).serveTaskGroup},
		{method: http.MethodGet, path: "/v1/tasks/{ref}/export", operationID: "exportTask", serve: (*Handler).serveTaskExport},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/run", operationID: "runTask", serve: (*Handler).serveTaskRun},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/run/preview", operationID: "previewRunTask", serve: serveTaskActionPreview("/v1/tasks/{ref}/run/preview", "runTask", "run")},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/suspend", operationID: "suspendTask", serve: (*Handler).serveTaskSuspend},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/suspend/preview", operationID: "previewSuspendTask", serve: serveTaskActionPreview("/v1/tasks/{ref}/suspend/preview", "suspendTask", "suspend")},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/resume", operationID: "resumeTask", serve: (*Handler).serveTaskResume},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/resume/preview", operationID: "previewResumeTask", serve: serveTaskActionPreview("/v1/tasks/{ref}/resume/preview", "resumeTask", "resume")},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/cancel", operationID: "cancelTask", serve: (*Handler).serveTaskCancel},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/cancel/preview", operationID: "previewCancelTask", serve: serveTaskActionPreview("/v1/tasks/{ref}/cancel/preview", "cancelTask", "cancel")},
		{method: http.MethodDelete, path: "/v1/tasks/{ref}", operationID: "deleteTask", serve: (*Handler).serveTaskDelete},
		{method: http.MethodDelete, path: "/v1/tasks/{ref}/preview", operationID: "previewDeleteTask", serve: serveTaskActionPreview("/v1/tasks/{ref}/preview", "deleteTask", "delete")},

		// Policies
		{method: http.MethodGet, path: "/v1/groups/{ref}/policies", operationID: "listGroupPolicies", serve: (*Handler).serveGroupPoliciesList},
		{method: http.MethodGet, path: "/v1/groups/{ref}/policies/effective", operationID: "listEffectiveGroupPolicies", serve: (*Handler).serveGroupEffectivePoliciesList},
		{method: http.MethodGet, path: "/v1/policies/outbreak", operationID: "getOutbreakPolicies", serve: (*Handler).serveOutbreakPoliciesGet},
		{method: http.MethodGet, path: "/v1/policies/{ref}", operationID: "getPolicy", serve: (*Handler).servePolicyGet},
		{method: http.MethodDelete, path: "/v1/policies/{ref}", operationID: "deletePolicy", serve: (*Handler).servePolicyDelete},
		{method: http.MethodDelete, path: "/v1/policies/{ref}/preview", operationID: "previewDeletePolicy", serve: servePolicyActionPreview("/v1/policies/{ref}/preview", "deletePolicy", "delete")},
		{method: http.MethodPost, path: "/v1/policies/{ref}/activate", operationID: "setPolicyActive", serve: (*Handler).servePolicyActivate},
		{method: http.MethodPost, path: "/v1/policies/{ref}/activate/preview", operationID: "previewSetPolicyActive", serve: servePolicyActionPreview("/v1/policies/{ref}/activate/preview", "setPolicyActive", "activate")},
		{method: http.MethodPost, path: "/v1/policies/{ref}/roaming", operationID: "makePolicyRoaming", serve: (*Handler).servePolicyRoaming},
		{method: http.MethodPost, path: "/v1/policies/{ref}/roaming/preview", operationID: "previewMakePolicyRoaming", serve: servePolicyActionPreview("/v1/policies/{ref}/roaming/preview", "makePolicyRoaming", "roaming")},
		{method: http.MethodGet, path: "/v1/policies/{ref}/profiles", operationID: "listPolicyProfiles", serve: (*Handler).servePolicyProfilesList},
		{method: http.MethodDelete, path: "/v1/policies/{ref}/profiles", operationID: "deletePolicyProfile", serve: (*Handler).servePolicyProfileDelete},
		{method: http.MethodDelete, path: "/v1/policies/{ref}/profiles/preview", operationID: "previewDeletePolicyProfile", serve: servePolicyActionPreview("/v1/policies/{ref}/profiles/preview", "deletePolicyProfile", "delete_profile")},

		// Events, Incidents, Queries, Reports
		{method: http.MethodGet, path: "/v1/events/notifications/settings", operationID: "getNotificationSettings", serve: (*Handler).serveNotificationSettingsGet},
		{method: http.MethodGet, path: "/v1/events/notifications/limits", operationID: "getNotificationLimits", serve: (*Handler).serveNotificationLimitsGet},
		{method: http.MethodGet, path: "/v1/events/siem/settings", operationID: "getSiemSettings", serve: (*Handler).serveSiemSettingsGet},
		{method: http.MethodGet, path: "/v1/events/sms/allowed", operationID: "getSmsSendersAllowed", serve: (*Handler).serveSmsSendersAllowedGet},
		{method: http.MethodGet, path: "/v1/events/spam", operationID: "getSpamList", serve: (*Handler).serveSpamListGet},
		{method: http.MethodDelete, path: "/v1/incidents/{ref}", operationID: "deleteIncident", serve: (*Handler).serveIncidentDelete},
		{method: http.MethodDelete, path: "/v1/incidents/{ref}/preview", operationID: "previewDeleteIncident", serve: serveDeleteByIntRefPreviewFor("/v1/incidents/{ref}/preview", "deleteIncident", adapter.RefKindIncident)},
		{method: http.MethodGet, path: "/v1/queries/{ref}", operationID: "getQuery", serve: (*Handler).serveQueryGet},
		{method: http.MethodDelete, path: "/v1/queries/{ref}", operationID: "deleteQuery", serve: (*Handler).serveQueryDelete},
		{method: http.MethodDelete, path: "/v1/queries/{ref}/preview", operationID: "previewDeleteQuery", serve: (*Handler).serveQueryDeletePreview},
		{method: http.MethodGet, path: "/v1/reports/types", operationID: "listReportTypes", serve: (*Handler).serveReportTypesList},
		{method: http.MethodGet, path: "/v1/reports/dashboards", operationID: "listDashboards", serve: (*Handler).serveDashboardsList},
		{method: http.MethodGet, path: "/v1/reports", operationID: "listReports", serve: (*Handler).serveReportsList},
		{method: http.MethodGet, path: "/v1/reports/{ref}", operationID: "getReport", serve: (*Handler).serveReportGet},
		{method: http.MethodDelete, path: "/v1/reports/{ref}", operationID: "deleteReport", serve: (*Handler).serveReportDelete},
		{method: http.MethodDelete, path: "/v1/reports/{ref}/preview", operationID: "previewDeleteReport", acceptsQuery: true, serve: (*Handler).serveReportDeletePreview},
	}
}

// --- Task handlers ---

func taskClosureRoutes() []route {
	return []route{
		{method: http.MethodPost, path: "/v1/tasks/statistics/request", operationID: "requestTaskStatistics", serve: (*Handler).serveTaskStatisticsRequest},
		{method: http.MethodGet, path: "/v1/tasks/{ref}/stats2", operationID: "getTaskStats2", serve: (*Handler).serveTaskStats2},
		{method: http.MethodGet, path: "/v1/tasks/{ref}/history-iterator", operationID: "getTaskHistory", serve: (*Handler).serveTaskHistory},
		{method: http.MethodGet, path: "/v1/tasks/{ref}/data", operationID: "getTaskData", serve: (*Handler).serveTaskDataGet},
		{method: http.MethodPost, path: "/v1/tasks", operationID: "createTask", serve: (*Handler).serveTaskCreate},
		{method: http.MethodPost, path: "/v1/deployments/install/preview", operationID: "previewCreateManualInstallation", serve: (*Handler).serveManualInstallationPreview},
		{method: http.MethodPost, path: "/v1/deployments/install", operationID: "createManualInstallation", serve: (*Handler).serveManualInstallationCreate},
		{method: http.MethodPatch, path: "/v1/tasks/{ref}", operationID: "updateTask", serve: (*Handler).serveTaskUpdate},
		{method: http.MethodPost, path: "/v1/tasks/{ref}/hosts/add", operationID: "addHostToTask", serve: (*Handler).serveTaskAddHost},
		{method: http.MethodPatch, path: "/v1/tasks/{ref}/start-event", operationID: "setTaskStartEvent", serve: (*Handler).serveTaskSetStartEvent},
		{method: http.MethodGet, path: "/v1/tasks/{ref}/start-event", operationID: "getTaskStartEvent", serve: (*Handler).serveTaskGetStartEvent},
		{method: http.MethodPost, path: "/v1/tasks/resolve", operationID: "resolveTaskId", serve: (*Handler).serveTaskResolve},
		{method: http.MethodPost, path: "/v1/tasks/credentials/update", operationID: "updateTaskCredPasswords", serve: (*Handler).serveTaskCredUpdate},
		{method: http.MethodPost, path: "/v1/tasks/credentials/cancel", operationID: "cancelTaskCredUpdate", serve: (*Handler).serveTaskCredCancel},
		{method: http.MethodGet, path: "/v1/tasks/revisions/{ref}", operationID: "getTaskByRevision", serve: (*Handler).serveTaskByRevision},
		{method: http.MethodPost, path: "/v1/tasks/revisions/{ref}/restore", operationID: "restoreTaskFromRevision", serve: (*Handler).serveTaskRestoreRevision},
		{method: http.MethodPost, path: "/v1/tasks/import", operationID: "importTask", serve: (*Handler).serveTaskImport},
		{method: http.MethodPost, path: "/v1/tasks/import/commit", operationID: "commitImportedTask", serve: (*Handler).serveTaskImportCommit},
		{method: http.MethodGet, path: "/v1/devices/{ref}/tasks", operationID: "listDeviceTasks", serve: (*Handler).serveDeviceTasksList},
		{method: http.MethodGet, path: "/v1/host-tasks/{ref}/data", operationID: "getHostTaskData", serve: (*Handler).serveHostTaskDataGet},
		{method: http.MethodPost, path: "/v1/host-tasks", operationID: "createHostTask", serve: (*Handler).serveHostTaskCreate},
		{method: http.MethodPatch, path: "/v1/host-tasks/{ref}", operationID: "updateHostTask", serve: (*Handler).serveHostTaskUpdate},
		{method: http.MethodDelete, path: "/v1/host-tasks/{ref}", operationID: "deleteHostTask", serve: (*Handler).serveHostTaskDelete},
		{method: http.MethodPatch, path: "/v1/host-tasks/{ref}/start-event", operationID: "setHostTaskStartEvent", serve: (*Handler).serveHostTaskSetStartEvent},
		{method: http.MethodGet, path: "/v1/host-tasks/{ref}/start-event", operationID: "getHostTaskStartEvent", serve: (*Handler).serveHostTaskGetStartEvent},
	}
}

// --- helpers ---

type taskResolveBody struct {
	PrtsTaskID string `json:"prts_task_id"`
}

type taskStatsRequestBody struct {
	TaskIDs []string `json:"task_ids"`
}

type credUpdateBody struct {
	User        string `json:"user"`
	NewPassword string `json:"new_password"`
	OldPassword string `json:"old_password,omitempty"`
	Actions     []struct {
		TaskID string `json:"task_id"`
		Action int    `json:"action"`
	} `json:"actions"`
}

type taskImportBody struct {
	BlobB64   string         `json:"blob_base64"`
	ExtraData map[string]any `json:"extra_data,omitempty"`
}

type taskImportCommitBody struct {
	ImportID string `json:"import_id"`
	Commit   bool   `json:"commit"`
}

func (h *Handler) serveTaskGroup(w *responseWriter, r *http.Request, requestID string) {
	h.serveReadByStrRef(w, r, requestID, "/v1/tasks/{ref}/group", adapter.RefKindTask, func(ctx context.Context, id string) (any, error) {
		gid, err := h.client.Tasks().GroupID(ctx, id)
		if err != nil {
			return nil, err
		}
		return map[string]any{"group_id": gid}, nil
	})
}

func (h *Handler) serveTaskAddHost(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/tasks/{ref}/hosts/add", r.URL.Path)
	id, ok := h.client.VerifyResourceRef(raw, adapter.RefKindTask)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body addHostBody
	h.serveWriteBody(w, r, requestID, "addHostToTask", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		if err := h.client.Tasks().AddHost(ctx, id, body.HostName); err != nil {
			return nil, 0, err
		}
		return map[string]any{"added": true, "host_name": body.HostName}, http.StatusOK, nil
	})
}

func (h *Handler) serveDeviceTasksList(w *responseWriter, r *http.Request, requestID string) {
	raw, ok := pathRef("/v1/devices/{ref}/tasks", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	ref, ok := h.client.VerifyDeviceRef(raw)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	h.serveSingleRead(w, r, requestID, func(ctx context.Context) (any, error) {
		ids, err := h.client.Tasks().ListForDevice(ctx, ref)
		if err != nil {
			return nil, err
		}
		refs := make([]adapter.ResourceRef, len(ids))
		for i, id := range ids {
			refs[i], err = h.client.EncodeResourceRef(adapter.RefKindTask, id)
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"items": ids, "refs": refs}, nil
	})
}

func (h *Handler) serveHostTaskDataGet(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/host-tasks/{ref}/data", r.URL.Path)
	srv, task, ok := parseHostTaskRef(raw)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	h.serveVersionedRead(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Tasks().GetHostTaskData(ctx, srv, task)
	})
}

func (h *Handler) serveHostTaskCreate(w *responseWriter, r *http.Request, requestID string) {
	var body hostTaskCreateBody
	h.serveWriteBody(w, r, requestID, "createHostTask", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		id, err := h.client.Tasks().CreateHostTask(ctx, body.ServerObjID, body.Data)
		if err != nil {
			return nil, 0, err
		}
		return map[string]any{"id": id, "ref": body.ServerObjID + "~" + id}, http.StatusCreated, nil
	})
}

func (h *Handler) serveHostTaskUpdate(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/host-tasks/{ref}", r.URL.Path)
	srv, task, ok := parseHostTaskRef(raw)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body dataBody
	h.serveResolvedWriteBody(w, r, requestID, "updateHostTask", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, error) { return h.client.Tasks().GetHostTaskData(ctx, srv, task) }, func(ctx context.Context) (any, int, error) {
		if err := h.client.Tasks().UpdateHostTask(ctx, srv, task, body.Data); err != nil {
			return nil, 0, err
		}
		return map[string]any{"updated": true}, http.StatusOK, nil
	})
}

func (h *Handler) serveHostTaskDelete(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/host-tasks/{ref}", r.URL.Path)
	srv, task, ok := parseHostTaskRef(raw)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	h.serveWriteBody(w, r, requestID, "deleteHostTask", func() bool { return true }, func(ctx context.Context) (any, int, error) {
		if err := h.client.Tasks().DeleteHostTask(ctx, srv, task); err != nil {
			return nil, 0, err
		}
		return map[string]any{"deleted": true}, http.StatusOK, nil
	})
}

func (h *Handler) serveHostTaskSetStartEvent(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/host-tasks/{ref}/start-event", r.URL.Path)
	srv, task, ok := parseHostTaskRef(raw)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body dataBody
	h.serveWriteBody(w, r, requestID, "setHostTaskStartEvent", func() bool {
		return h.decodeStrictBody(w, r, requestID, &body)
	}, func(ctx context.Context) (any, int, error) {
		if err := h.client.Tasks().SetHostTaskStartEvent(ctx, srv, task, body.Data); err != nil {
			return nil, 0, err
		}
		return map[string]any{"updated": true}, http.StatusOK, nil
	})
}

func (h *Handler) serveHostTaskGetStartEvent(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/host-tasks/{ref}/start-event", r.URL.Path)
	srv, task, ok := parseHostTaskRef(raw)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	h.serveReadNoBody(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Tasks().GetHostTaskStartEvent(ctx, srv, task)
	})
}

type addHostBody struct {
	HostName string `json:"host_name"`
}

type hostTaskCreateBody struct {
	ServerObjID string         `json:"server_obj_id"`
	Data        map[string]any `json:"data"`
}
