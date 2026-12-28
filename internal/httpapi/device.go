package httpapi

import (
	"net/http"
)

func (h *Handler) serveDevice(w *responseWriter, r *http.Request, id string) {
	if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		WriteProblem(w, 422, "invalid_request", "Device lookup does not accept a body", id, "", nil)
		return
	}
	device, err := h.client.Devices().Get(r.Context(), w.deviceRef, nil)
	if err != nil {
		h.writeOperationError(w, id, err)
		return
	}
	if device.ETag != "" {
		w.Header().Set("ETag", device.ETag)
	}
	if err := writeJSON(w, renderDevice(device)); err != nil {
		w.writeError = true
	}
}
