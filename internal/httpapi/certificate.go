package httpapi

import (
	"context"
	"net/http"
	"strconv"
)

// KSC expects integer selectors even when the caller uses a URL query.
// Preserve existing numeric GET bodies, but reject ambiguous mixed sources.
func (h *Handler) certificateSelectors(w *responseWriter, r *http.Request, requestID string) (int32, int32, bool) {
	invalid := func() {
		WriteProblem(w, 422, "invalid_query", "Expected one certificate function (1-5) and an optional server ID", requestID, "", nil)
	}
	var in struct {
		Function int32  `json:"nFunction"`
		Server   *int32 `json:"nVServerId"`
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		if r.URL.RawQuery != "" {
			invalid()
			return 0, 0, false
		}
		if !h.decodeStrictBody(w, r, requestID, &in) {
			return 0, 0, false
		}
	} else {
		for name, values := range r.URL.Query() {
			if len(values) != 1 {
				invalid()
				return 0, 0, false
			}
			n, err := strconv.ParseInt(values[0], 10, 32)
			if err != nil {
				invalid()
				return 0, 0, false
			}
			switch name {
			case "nFunction":
				in.Function = int32(n)
			case "nVServerId":
				in.Server = new(int32(n))
			default:
				invalid()
				return 0, 0, false
			}
		}
	}
	if in.Server == nil {
		in.Server = new(int32(-1))
	}
	if in.Function < 1 || in.Function > 5 || *in.Server < -1 {
		invalid()
		return 0, 0, false
	}
	return *in.Server, in.Function, true
}

func (h *Handler) serveCertificateRead(
	w *responseWriter, r *http.Request, requestID string,
	read func(context.Context, map[string]any) (any, error),
) {
	server, fn, ok := h.certificateSelectors(w, r, requestID)
	if !ok {
		return
	}
	params := map[string]any{"nFunction": fn, "nVServerId": server}
	h.serveReadResult(w, r, requestID, func(ctx context.Context) (any, error) { return read(ctx, params) })
}

func (h *Handler) serveCertificateMetadata(w *responseWriter, r *http.Request, requestID string) {
	if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		WriteProblem(w, 422, "invalid_request", "Read request does not accept a body", requestID, "", nil)
		return
	}
	server, fn, ok := h.certificateSelectors(w, r, requestID)
	if !ok {
		return
	}
	h.servePage(w, r, requestID, func(ctx context.Context) (any, error) {
		return h.client.Server().CertificateMetadata(ctx, server, fn)
	})
}
