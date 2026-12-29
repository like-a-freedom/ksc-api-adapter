package httpapi

import (
	"net/http"
	"strconv"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func renderWriteOutcome(w http.ResponseWriter, status int, etag, location string, payload any) error {
	if accepted, ok := payload.(adapter.AcceptedOperation); ok {
		return renderAccepted(w, accepted)
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	if location != "" {
		w.Header().Set("Location", location)
	}
	return writeJSONStatus(w, status, payload)
}

func renderAccepted(w http.ResponseWriter, accepted adapter.AcceptedOperation) error {
	if accepted.Location != "" {
		w.Header().Set("Location", accepted.Location)
	}
	secs := int(accepted.RetryAfter.Seconds())
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	return writeJSONStatus(w, http.StatusAccepted, accepted)
}

// Only publish links for resources with a signed reference and a GET route.
func createdLocation(op adapter.Operation, payload any) string {
	if group, ok := payload.(adapter.WriteOutcome[adapter.GroupView]); ok && group.Resource != nil {
		return "/v1/groups/" + group.Resource.Ref.String()
	}
	values, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	ref, ok := values["ref"].(string)
	if !ok || ref == "" {
		return ""
	}
	switch op {
	case adapter.OpCreateTask:
		return "/v1/tasks/" + ref
	case adapter.OpCreateManualInstallation:
		return "/v1/tasks/" + ref + "/deployment"
	case adapter.OpCreateQuery, adapter.OpImportQuery:
		return "/v1/queries/" + ref
	case adapter.OpCreateReport:
		return "/v1/reports/" + ref
	case adapter.OpCreateMoveRule:
		return "/v1/move-rules/" + ref
	case adapter.OpCreateNetwork:
		return "/v1/networks/" + ref
	case adapter.OpCreateScanRange:
		return "/v1/scan-ranges/" + ref
	case adapter.OpCreatePolicy, adapter.OpImportPolicy, adapter.OpImportPolicyByURI, adapter.OpCopyOrMovePolicy:
		return "/v1/policies/" + ref
	}
	return ""
}
