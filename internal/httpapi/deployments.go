package httpapi

import (
	"context"
	"net/http"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

type deploymentRunBody struct {
	AssignmentMode string              `json:"assignment_mode"`
	TargetRefs     []adapter.DeviceRef `json:"target_refs,omitempty"`
}

func (h *Handler) serveTaskDeployment(w *responseWriter, r *http.Request, requestID string) {
	raw, ok := pathRef("/v1/tasks/{ref}/deployment", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	ref, err := adapter.ParseResourceRef(raw)
	if err != nil || ref.Kind() != adapter.RefKindTask {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	view, err := h.client.Deployments().Task(r.Context(), ref)
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	w.Header().Set("ETag", view.ETag)
	h.writeJSONResult(w, requestID, http.StatusOK, view)
}

func (h *Handler) serveDeploymentPackage(w *responseWriter, r *http.Request, requestID string) {
	raw, ok := pathRef("/v1/packages/{ref}/deployment", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	ref, err := adapter.ParseResourceRef(raw)
	if err != nil || ref.Kind() != adapter.RefKindPackage {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	view, err := h.client.Deployments().Package(r.Context(), ref)
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	w.Header().Set("ETag", view.ETag)
	h.writeJSONResult(w, requestID, http.StatusOK, view)
}

func (h *Handler) serveDeploymentRunPreview(w *responseWriter, r *http.Request, requestID string) {
	raw, ok := pathRef("/v1/tasks/{ref}/deployment/run/preview", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	ref, err := adapter.ParseResourceRef(raw)
	if err != nil || ref.Kind() != adapter.RefKindTask {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body deploymentRunBody
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	preview, err := h.client.Deployments().PreviewTaskRun(r.Context(), ref, adapter.DeploymentRunInput{
		AssignmentMode: body.AssignmentMode, TargetRefs: body.TargetRefs,
	})
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	// Matches serveDeploymentRun's max(1, len(targetRefs)) floor.
	preview.WouldBeAllowed = preview.WouldBeAllowed && h.deploymentWriteAllowed(r.Context(), adapter.OpRunDeploymentTask, max(preview.SelectedCount, 1), preview.Task.Assignment.GroupRef)
	w.Header().Set("ETag", preview.ETag)
	h.writeJSONResult(w, requestID, http.StatusOK, preview)
}

func (h *Handler) serveDeploymentRun(w *responseWriter, r *http.Request, requestID string) {
	raw, ok := pathRef("/v1/tasks/{ref}/deployment/run", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body deploymentRunBody
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	desc, _ := adapter.LookupDescriptorByOpenAPIID("runDeploymentTask")
	input := adapter.DeploymentRunInput{AssignmentMode: body.AssignmentMode, TargetRefs: body.TargetRefs}
	targetRefs := deviceRefStrings(body.TargetRefs)
	executeWritePipeline(w, r, requestID, raw, WritePipelineConfig{
		TargetGeneration: h.client.TargetGeneration(), KSCAccount: h.kscAccount,
		RequireIfMatch: true,
		Descriptor:     desc, Policy: h.policy, AuditSink: h.auditSink, Logger: h.logger,
		TargetRefs: targetRefs, TargetCount: max(1, len(targetRefs)),
		VerifyMAC: func(ref string) bool {
			if _, ok := h.client.VerifyResourceRef(ref, adapter.RefKindTask); !ok {
				return false
			}
			return verifyDeviceRefSet(h.client, body.TargetRefs)
		},
		Resolve: func(ctx context.Context, ref string) (adapter.ETag, error) {
			taskRef, err := adapter.ParseResourceRef(ref)
			if err != nil {
				return adapter.ETag{}, &adapter.Error{Code: adapter.ErrNotFound, Message: "resource not found"}
			}
			preview, err := h.client.Deployments().PreviewTaskRun(ctx, taskRef, input)
			if err != nil {
				return adapter.ETag{}, err
			}
			return adapter.ParseStrongETag(preview.ETag)
		},
		MutateAny: func(ctx context.Context, _ time.Duration) (any, string, adapter.Outcome, adapter.Guarantee, *adapter.ReconcileHint, int, error) {
			taskRef, err := adapter.ParseResourceRef(raw)
			if err != nil {
				return nil, "", "", "", nil, 0, &adapter.Error{Code: adapter.ErrNotFound, Message: "resource not found"}
			}
			if err := h.client.Deployments().RunTask(ctx, taskRef, input, r.Header.Get("If-Match")); err != nil {
				return nil, "", "", "", nil, 0, err
			}
			return adapter.AcceptedOperation{
				Operation: adapter.OpRunDeploymentTask, Outcome: adapter.OutcomeAccepted,
				Guarantee: adapter.GuaranteeAccepted, Location: "/v1/tasks/" + raw + "/deployment",
				RetryAfter: time.Second, Race: "possible",
			}, "", adapter.OutcomeAccepted, adapter.GuaranteeAccepted, nil, http.StatusAccepted, nil
		},
	})
}

func (h *Handler) serveManualInstallationPreview(w *responseWriter, r *http.Request, requestID string) {
	var body adapter.ManualInstallationInput
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	preview, err := h.client.Deployments().PreviewManualInstallation(r.Context(), body)
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	preview.WouldBeAllowed = preview.WouldBeAllowed && h.deploymentWriteAllowed(r.Context(), adapter.OpCreateManualInstallation, len(body.TargetRefs), nil)
	w.Header().Set("ETag", preview.ETag)
	h.writeJSONResult(w, requestID, http.StatusOK, preview)
}

func (h *Handler) serveManualInstallationCreate(w *responseWriter, r *http.Request, requestID string) {
	var body adapter.ManualInstallationInput
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	desc, _ := adapter.LookupDescriptorByOpenAPIID("createManualInstallation")
	targetRefs := deviceRefStrings(body.TargetRefs)
	executeWritePipeline(w, r, requestID, "", WritePipelineConfig{
		TargetGeneration: h.client.TargetGeneration(), KSCAccount: h.kscAccount,
		RequireIfMatch: true,
		Descriptor:     desc, Policy: h.policy, AuditSink: h.auditSink, Logger: h.logger,
		TargetRefs: targetRefs, TargetCount: len(targetRefs),
		VerifyMAC: func(string) bool {
			_, packageOK := h.client.VerifyIntResourceRef(body.PackageRef.String(), adapter.RefKindPackage)
			return packageOK && verifyDeviceRefSet(h.client, body.TargetRefs)
		},
		Resolve: func(ctx context.Context, _ string) (adapter.ETag, error) {
			preview, err := h.client.Deployments().PreviewManualInstallation(ctx, body)
			if err != nil {
				return adapter.ETag{}, err
			}
			return adapter.ParseStrongETag(preview.ETag)
		},
		MutateAny: func(ctx context.Context, _ time.Duration) (any, string, adapter.Outcome, adapter.Guarantee, *adapter.ReconcileHint, int, error) {
			receipt, err := h.client.Deployments().CreateManualInstallation(ctx, body, r.Header.Get("If-Match"))
			if err != nil {
				if !receipt.Ref.IsZero() {
					return nil, "", adapter.OutcomeUnknown, adapter.GuaranteeAccepted,
						&adapter.ReconcileHint{Method: http.MethodGet, Href: "/v1/tasks/" + receipt.Ref.String() + "/deployment"}, 0, nil
				}
				return nil, "", "", "", nil, 0, err
			}
			return map[string]any{
				"ref":               receipt.Ref.String(),
				"state":             receipt.State,
				"schedule":          receipt.Schedule,
				"start_requested":   receipt.StartRequested,
				"execution_history": receipt.ExecutionHistory,
			}, "", adapter.OutcomeSucceeded, adapter.GuaranteeAccepted, nil, http.StatusCreated, nil
		},
	})
}

func (h *Handler) deploymentWriteAllowed(ctx context.Context, operation adapter.Operation, targetCount int, group *adapter.GroupRef) bool {
	descriptor, ok := adapter.LookupDescriptor(operation)
	if !ok || h.policy == nil {
		return false
	}
	intent := adapter.Intent{Operation: operation, Impact: descriptor.Impact, TargetGeneration: h.client.TargetGeneration(), TargetCount: targetCount}
	if group != nil {
		intent.RequestedGroup = group
		if id, found := h.client.ResolveGroupID(group.String()); found {
			resolved := int(id)
			intent.ResolvedGroupID = &resolved
		}
	}
	return h.policy.Authorize(ctx, intent) == nil
}

func verifyDeviceRefSet(c *adapter.Client, refs []adapter.DeviceRef) bool {
	if len(refs) > 100 {
		return false
	}
	for _, ref := range refs {
		if _, ok := c.VerifyDeviceRef(ref.String()); !ok {
			return false
		}
	}
	return true
}

func deviceRefStrings(refs []adapter.DeviceRef) []string {
	values := make([]string, 0, len(refs))
	for _, ref := range refs {
		values = append(values, ref.String())
	}
	return values
}
