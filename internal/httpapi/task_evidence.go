package httpapi

import (
	"context"
	"net/http"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func (h *Handler) taskID(w *responseWriter, r *http.Request, requestID, path string) (string, bool) {
	raw, _ := pathRef(path, r.URL.Path)
	id, ok := h.client.VerifyResourceRef(raw, adapter.RefKindTask)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
	}
	return id, ok
}
func (h *Handler) serveTaskResults(w *responseWriter, r *http.Request, requestID string) {
	id, ok := h.taskID(w, r, requestID, "/v1/tasks/{ref}/results")
	if !ok {
		return
	}
	var input adapter.TaskResultQuery
	if !h.decodeQuery(w, r, requestID, &input) {
		return
	}
	h.servePage(w, r, requestID, func(ctx context.Context) (any, error) { return h.client.Tasks().Results(ctx, id, input) })
}
func (h *Handler) serveTaskEvents(w *responseWriter, r *http.Request, requestID string) {
	id, ok := h.taskID(w, r, requestID, "/v1/tasks/{ref}/history")
	if !ok {
		return
	}
	var input adapter.TaskHistoryQuery
	if !h.decodeQuery(w, r, requestID, &input) {
		return
	}
	h.servePage(w, r, requestID, func(ctx context.Context) (any, error) { return h.client.Tasks().History(ctx, id, input) })
}
func (h *Handler) serveDeviceTaskEvents(w *responseWriter, r *http.Request, requestID string) {
	raw, _ := pathRef("/v1/devices/{ref}/task-history", r.URL.Path)
	ref, ok := h.client.VerifyDeviceRef(raw)
	if !ok {
		WriteProblem(w, http.StatusNotFound, string(adapter.ErrNotFound), "Resource not found", requestID, "", nil)
		return
	}
	var input adapter.TaskHistoryQuery
	if !h.decodeQuery(w, r, requestID, &input) {
		return
	}
	h.servePage(w, r, requestID, func(ctx context.Context) (any, error) { return h.client.Tasks().DeviceHistory(ctx, ref, input) })
}
