package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

type moveDevicesBody struct {
	ExpectedTargetETag string            `json:"expected_target_etag,omitempty"`
	TargetGroupRef     string            `json:"target_group_ref"`
	DeviceRefs         []string          `json:"device_refs"`
	ExpectedETags      map[string]string `json:"expected_etags,omitempty"`
}

func (h *Handler) serveDevicesMove(w *responseWriter, r *http.Request, requestID string) {
	desc, _ := adapter.LookupDescriptorByOpenAPIID("moveDevices")
	var body moveDevicesBody
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	if !h.validateMove(w, requestID, desc, body, true) {
		return
	}
	executeWritePipeline(w, r, requestID, body.TargetGroupRef, WritePipelineConfig{
		TargetGeneration: h.client.TargetGeneration(),
		KSCAccount:       h.kscAccount,
		IsBulk:           true, TargetCount: len(body.DeviceRefs),
		TargetRefs:         body.DeviceRefs,
		AsyncActionMaxWait: h.asyncActionMaxWait,
		Descriptor:         desc,
		Policy:             h.policy,
		AuditSink:          h.auditSink,
		Logger:             h.logger,
		VerifyMAC: func(ref string) bool {
			if _, ok := h.client.VerifyGroupRef(ref); !ok {
				return false
			}
			for _, dr := range body.DeviceRefs {
				if _, ok := h.client.VerifyDeviceRef(dr); !ok {
					return false
				}
			}
			return true
		},
		Resolve: func(ctx context.Context, ref string) (adapter.ETag, error) {
			parsed, ok := h.client.VerifyGroupRef(ref)
			if !ok {
				return adapter.ETag{}, errors.New("invalid group ref")
			}
			view, err := h.client.Groups().Get(ctx, parsed)
			if err != nil {
				return adapter.ETag{}, err
			}
			return adapter.ParseStrongETag(view.ETag)
		},
		MutateAny: func(ctx context.Context, _ time.Duration) (any, string, adapter.Outcome, adapter.Guarantee, *adapter.ReconcileHint, int, error) {
			target, _ := h.client.VerifyGroupRef(body.TargetGroupRef)
			drefs := make([]adapter.DeviceRef, 0, len(body.DeviceRefs))
			for _, dr := range body.DeviceRefs {
				parsed, _ := h.client.VerifyDeviceRef(dr)
				drefs = append(drefs, parsed)
			}
			out, err := h.client.Devices().Move(ctx, adapter.MoveDevicesInput{
				ExpectedTargetETag: body.ExpectedTargetETag,
				TargetGroupRef:     target,
				DeviceRefs:         drefs,
				ExpectedETags:      body.ExpectedETags,
			})
			return out, "", out.Outcome, out.Guarantee, nil, http.StatusOK, err
		},
	})
}

func (h *Handler) serveDevicesMovePreview(w *responseWriter, r *http.Request, requestID string) {
	desc, _ := adapter.LookupDescriptorByOpenAPIID("moveDevices")
	var body moveDevicesBody
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	if !h.validateMove(w, requestID, desc, body, false) {
		return
	}
	group, ok := h.client.VerifyGroupRef(body.TargetGroupRef)
	if !ok {
		h.writeOperationError(w, requestID, &adapter.Error{Code: adapter.ErrNotFound})
		return
	}
	devices := make([]adapter.DeviceRef, len(body.DeviceRefs))
	for i, raw := range body.DeviceRefs {
		ref, ok := h.client.VerifyDeviceRef(raw)
		if !ok {
			h.writeOperationError(w, requestID, &adapter.Error{Code: adapter.ErrNotFound})
			return
		}
		devices[i] = ref
	}
	target, err := h.client.Groups().Get(r.Context(), group)
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	current, err := h.client.Devices().InspectMove(r.Context(), group, devices)
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	for ref, expected := range body.ExpectedETags {
		if current.ExpectedETags[ref] != expected {
			h.writeOperationError(w, requestID, &adapter.Error{Code: adapter.ErrPreconditionFailed})
			return
		}
	}
	if body.ExpectedTargetETag != "" && body.ExpectedTargetETag != target.ETag {
		h.writeOperationError(w, requestID, &adapter.Error{Code: adapter.ErrPreconditionFailed})
		return
	}
	var proposed any
	if current.Eligible == len(devices) {
		body.ExpectedTargetETag = target.ETag
		body.ExpectedETags = current.ExpectedETags
		proposed = body
	}
	h.writePreviewCtx(r.Context(), w, requestID, desc, target.ETag, current, proposed, &current.Eligible, nil, []string{"effective_policy_changes", "inherited_task_changes"})
}

func (h *Handler) validateMove(w *responseWriter, requestID string, desc adapter.OperationDescriptor, body moveDevicesBody, execute bool) bool {
	reject := func(code adapter.ErrorCode) bool {
		h.writeOperationError(w, requestID, &adapter.Error{Code: code})
		return false
	}
	if strings.TrimSpace(body.TargetGroupRef) == "" || len(body.DeviceRefs) == 0 || len(body.DeviceRefs) > desc.MaxTargets {
		return reject(adapter.ErrInvalidRequest)
	}
	if body.ExpectedTargetETag != "" {
		if _, err := adapter.ParseStrongETag(body.ExpectedTargetETag); err != nil {
			return reject(adapter.ErrInvalidRequest)
		}
	}
	seen := make(map[string]bool, len(body.DeviceRefs))
	for _, ref := range body.DeviceRefs {
		if seen[ref] {
			return reject(adapter.ErrInvalidRequest)
		}
		seen[ref] = true
		if execute && h.policy.RequiresIfMatch(desc) && body.ExpectedETags[ref] == "" {
			return reject(adapter.ErrPreconditionRequired)
		}
	}
	for ref, tag := range body.ExpectedETags {
		if _, err := adapter.ParseStrongETag(tag); err != nil || !seen[ref] {
			return reject(adapter.ErrInvalidRequest)
		}
	}
	return true
}

type updateDeviceBody struct {
	DisplayName string `json:"display_name"`
}

func (h *Handler) serveDeviceUpdate(w *responseWriter, r *http.Request, requestID string) {
	desc, _ := adapter.LookupDescriptorByOpenAPIID("updateDevice")
	rawRef, ok := pathRef("/v1/devices/{ref}", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body updateDeviceBody
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	executeWritePipeline(w, r, requestID, rawRef, WritePipelineConfig{
		TargetGeneration:   h.client.TargetGeneration(),
		KSCAccount:         h.kscAccount,
		AsyncActionMaxWait: h.asyncActionMaxWait,
		Descriptor:         desc,
		Policy:             h.policy,
		AuditSink:          h.auditSink,
		Logger:             h.logger,
		VerifyMAC: func(ref string) bool {
			_, ok := h.client.VerifyDeviceRef(ref)
			return ok
		},
		Resolve: func(ctx context.Context, ref string) (adapter.ETag, error) {
			parsed, ok := h.client.VerifyDeviceRef(ref)
			if !ok {
				return adapter.ETag{}, errors.New("invalid ref")
			}
			return h.client.Devices().Fingerprint(ctx, parsed)
		},
		MutateAny: func(ctx context.Context, _ time.Duration) (any, string, adapter.Outcome, adapter.Guarantee, *adapter.ReconcileHint, int, error) {
			parsed, _ := h.client.VerifyDeviceRef(rawRef)
			ifMatch, _ := adapter.ParseStrongETag(r.Header.Get("If-Match"))
			out, err := h.client.Devices().Update(ctx, parsed, adapter.DeviceUpdateInput{DisplayName: body.DisplayName}, adapter.WriteOptions{IfMatch: ifMatch})
			return out, out.ETag, out.Outcome, out.Guarantee, out.Reconcile, http.StatusOK, err
		},
	})
}

func (h *Handler) serveDeviceUpdatePreview(w *responseWriter, r *http.Request, requestID string) {
	desc, _ := adapter.LookupDescriptorByOpenAPIID("updateDevice")
	rawRef, ok := pathRef("/v1/devices/{ref}/preview", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var body updateDeviceBody
	if !h.decodeStrictBody(w, r, requestID, &body) {
		return
	}
	h.previewDevice(w, r, requestID, rawRef, desc, body, nil)
}

func (h *Handler) serveDeviceDelete(w *responseWriter, r *http.Request, requestID string) {
	desc, _ := adapter.LookupDescriptorByOpenAPIID("deleteDevice")
	rawRef, ok := pathRef("/v1/devices/{ref}", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	executeWritePipeline(w, r, requestID, rawRef, WritePipelineConfig{
		TargetGeneration:   h.client.TargetGeneration(),
		KSCAccount:         h.kscAccount,
		AsyncActionMaxWait: h.asyncActionMaxWait,
		Descriptor:         desc,
		Policy:             h.policy,
		AuditSink:          h.auditSink,
		Logger:             h.logger,
		VerifyMAC: func(ref string) bool {
			_, ok := h.client.VerifyDeviceRef(ref)
			return ok
		},
		Resolve: func(ctx context.Context, ref string) (adapter.ETag, error) {
			parsed, ok := h.client.VerifyDeviceRef(ref)
			if !ok {
				return adapter.ETag{}, errors.New("invalid ref")
			}
			return h.client.Devices().Fingerprint(ctx, parsed)
		},
		MutateAny: func(ctx context.Context, _ time.Duration) (any, string, adapter.Outcome, adapter.Guarantee, *adapter.ReconcileHint, int, error) {
			parsed, _ := h.client.VerifyDeviceRef(rawRef)
			ifMatch, _ := adapter.ParseStrongETag(r.Header.Get("If-Match"))
			out, err := h.client.Devices().Delete(ctx, parsed, adapter.WriteOptions{IfMatch: ifMatch})
			return out, out.ETag, out.Outcome, out.Guarantee, out.Reconcile, http.StatusOK, err
		},
	})
}

func (h *Handler) serveDeviceDeletePreview(w *responseWriter, r *http.Request, requestID string) {
	desc, _ := adapter.LookupDescriptorByOpenAPIID("deleteDevice")
	rawRef, ok := pathRef("/v1/devices/{ref}/preview", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	h.previewDevice(w, r, requestID, rawRef, desc, map[string]string{"action": "delete"}, []adapter.RiskItem{{Code: "unassigned_only", Message: "Only devices in Unassigned can be deleted"}})
}

func (h *Handler) serveDeviceWOL(w *responseWriter, r *http.Request, requestID string) {
	desc, _ := adapter.LookupDescriptorByOpenAPIID("sendDeviceWol")
	rawRef, ok := pathRef("/v1/devices/{ref}/wol", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	executeWritePipeline(w, r, requestID, rawRef, WritePipelineConfig{
		TargetGeneration:   h.client.TargetGeneration(),
		KSCAccount:         h.kscAccount,
		AsyncActionMaxWait: h.asyncActionMaxWait,
		Descriptor:         desc,
		Policy:             h.policy,
		AuditSink:          h.auditSink,
		Logger:             h.logger,
		VerifyMAC: func(ref string) bool {
			_, ok := h.client.VerifyDeviceRef(ref)
			return ok
		},
		Resolve: func(ctx context.Context, ref string) (adapter.ETag, error) {
			parsed, ok := h.client.VerifyDeviceRef(ref)
			if !ok {
				return adapter.ETag{}, errors.New("invalid ref")
			}
			if _, err := h.client.Devices().Get(ctx, parsed, []adapter.DeviceField{adapter.DisplayName}); err != nil {
				return adapter.ETag{}, err
			}
			return adapter.ETag{}, nil
		},
		MutateAny: func(ctx context.Context, _ time.Duration) (any, string, adapter.Outcome, adapter.Guarantee, *adapter.ReconcileHint, int, error) {
			parsed, _ := h.client.VerifyDeviceRef(rawRef)
			out, err := h.client.Devices().SendWOL(ctx, parsed)
			return out, out.ETag, out.Outcome, out.Guarantee, out.Reconcile, http.StatusOK, err
		},
	})
}

func (h *Handler) serveDeviceWOLPreview(w *responseWriter, r *http.Request, requestID string) {
	desc, _ := adapter.LookupDescriptorByOpenAPIID("sendDeviceWol")
	rawRef, ok := pathRef("/v1/devices/{ref}/wol/preview", r.URL.Path)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	h.previewDevice(w, r, requestID, rawRef, desc, map[string]string{"action": "send_wol"}, nil)
}

func (h *Handler) previewDevice(w *responseWriter, r *http.Request, requestID, raw string, desc adapter.OperationDescriptor, proposed any, risks []adapter.RiskItem) {
	ref, ok := h.client.VerifyDeviceRef(raw)
	if !ok {
		h.writeOperationError(w, requestID, &adapter.Error{Code: adapter.ErrNotFound})
		return
	}
	current, err := h.client.Devices().Get(r.Context(), ref, []adapter.DeviceField{adapter.DisplayName})
	if err != nil {
		h.writeOperationError(w, requestID, err)
		return
	}
	one := 1
	h.writePreviewCtx(r.Context(), w, requestID, desc, current.ETag, renderDevice(current), proposed, &one, risks, nil)
}
