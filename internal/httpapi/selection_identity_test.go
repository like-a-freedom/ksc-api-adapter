package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestOperationalReadsSelectionChecksReturnedIDWhenPresent(t *testing.T) {
	for _, tc := range []struct {
		name       string
		returnedID string
		wantStatus int
		wantSearch int
	}{
		{name: "mismatch", returnedID: `,"KLQRS_QUERY_ID":12`, wantStatus: http.StatusBadGateway},
		{name: "ID omitted", wantStatus: http.StatusOK, wantSearch: 1},
		{name: "matching ID", returnedID: `,"KLQRS_QUERY_ID":11`, wantStatus: http.StatusOK, wantSearch: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, c, peer, _ := operationalPeer(t, "", func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
				if !strings.HasSuffix(call.Method, "QueriesStorage.GetQuery") {
					return false
				}
				writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"KLQRS_QUERY_TYPE":1,"KLQRS_QUERY_GUID":"guid-1","KLQRS_QUERY_DATA":{"type":"params","value":{"Name":"Lab","Query":"(KLHST_WKS_STATUS_ID=2)"}}%s}}`, tc.returnedID))
				return true
			})
			input := queryRequest(t, c)
			response := workflowRequest(h, "POST", "/v1/devices/search", input)
			if response.Code != tc.wantStatus || countHTTPCalls(peer.Calls(), "/api/v1.0/HostGroup.FindHosts") != tc.wantSearch {
				t.Fatalf("selection ID response status=%d searches=%d, want status=%d searches=%d body=%s", response.Code, countHTTPCalls(peer.Calls(), "/api/v1.0/HostGroup.FindHosts"), tc.wantStatus, tc.wantSearch, response.Body.String())
			}
		})
	}
}
