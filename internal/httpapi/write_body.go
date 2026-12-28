package httpapi

import (
	"context"
	"net/http"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

type nameBody struct {
	Name string `json:"name"`
}

type dataBody struct {
	Data map[string]any `json:"data"`
}

type requestIDBody struct {
	RequestID string `json:"request_id"`
}

func (h *Handler) serveWriteBody(w *responseWriter, r *http.Request, requestID, openAPIID string, decode func() bool, mutate func(ctx context.Context) (any, int, error)) {
	h.serveResolvedWriteBody(w, r, requestID, openAPIID, decode, nil, mutate)
}

func (h *Handler) serveResolvedWriteBody(w *responseWriter, r *http.Request, requestID, openAPIID string, decode func() bool, get func(context.Context) (any, error), mutate func(ctx context.Context) (any, int, error)) {
	desc, _ := adapter.LookupDescriptorByOpenAPIID(openAPIID)
	if !decode() {
		return
	}
	// POST-body reads (ImpactRead descriptors served via serveWriteBody):
	// a failed read has no ambiguous write outcome, so surface the honest
	// mapped problem instead of the write pipeline's outcome_unknown.
	if desc.Impact == adapter.ImpactRead {
		payload, status, err := mutate(r.Context())
		if err != nil {
			h.writeOperationError(w, requestID, err)
			return
		}
		if status == 0 {
			status = http.StatusOK
		}
		h.writeJSONResult(w, requestID, status, payload)
		return
	}
	var resolve func(context.Context, string) (adapter.ETag, error)
	if get != nil {
		resolve = func(ctx context.Context, _ string) (adapter.ETag, error) {
			_, tag, err := resolveETagFrom(get)(ctx)
			return tag, err
		}
	}
	executeWritePipeline(w, r, requestID, "", WritePipelineConfig{
		Resolve: resolve, AsyncActionMaxWait: h.asyncActionMaxWait,
		TargetGeneration: h.client.TargetGeneration(), KSCAccount: h.kscAccount,
		Descriptor: desc, Policy: h.policy, AuditSink: h.auditSink, Logger: h.logger,
		MutateAny: func(ctx context.Context, _ time.Duration) (any, string, adapter.Outcome, adapter.Guarantee, *adapter.ReconcileHint, int, error) {
			payload, status, err := mutate(ctx)
			if err != nil {
				return nil, "", "", "", nil, 0, err
			}
			outcome := adapter.OutcomeSucceeded
			if status == http.StatusAccepted {
				// These acknowledgments have no durable status resource for polling.
				outcome = adapter.OutcomeAccepted
				status = http.StatusOK
			}
			// Keep existing object fields, and wrap scalar native results so every
			// acknowledgment carries the same operation, outcome and guarantee.
			values, ok := payload.(map[string]any)
			if !ok || values == nil {
				values = make(map[string]any)
				if payload != nil && !ok {
					values["result"] = payload
				}
			}
			return values, "", outcome, adapter.GuaranteeAccepted, nil, status, nil
		},
	})
}

func (h *Handler) serveGenericWrite(w *responseWriter, r *http.Request, requestID, openAPIID string, fn func(context.Context, map[string]any) (any, error)) {
	var body map[string]any
	h.serveWriteBody(w, r, requestID, openAPIID, func() bool {
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			return h.decodeStrictBody(w, r, requestID, &body)
		}
		return true
	}, func(ctx context.Context) (any, int, error) {
		out, err := fn(ctx, body)
		if err != nil {
			return nil, 0, err
		}
		return out, http.StatusOK, nil
	})
}

func (h *Handler) serveWritePreview(w *responseWriter, r *http.Request, requestID, openAPIID string, proposed any) {
	desc, _ := adapter.LookupDescriptorByOpenAPIID(openAPIID)
	if !h.decodeStrictBody(w, r, requestID, proposed) {
		return
	}
	h.writePreviewCtx(r.Context(), w, requestID, desc, "", nil, proposed, nil, nil, nil)
}
