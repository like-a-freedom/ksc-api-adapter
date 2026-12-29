package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func (h *Handler) serveDevice(w *responseWriter, r *http.Request, id string) {
	if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		WriteProblem(w, 422, "invalid_request", "Device lookup does not accept a body", id, "", nil)
		return
	}
	var fields []adapter.DeviceField
	if r.URL.RawQuery != "" {
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(q) != 1 || len(q["fields"]) != 1 || q.Get("fields") == "" {
			WriteProblem(w, 422, "invalid_request", "Expected one list of device fields", id, "fields", nil)
			return
		}
		for _, key := range strings.Split(q.Get("fields"), ",") {
			fields = append(fields, adapter.DeviceField(key))
		}
	}
	device, err := h.client.Devices().Get(r.Context(), w.deviceRef, fields)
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
