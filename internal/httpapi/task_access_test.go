package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func httpTaskAccessRow(groupID int) string {
	destination := 0
	if groupID == -1 {
		destination = 3
	}
	return fmt.Sprintf(`{"type":"params","value":{"strGroupTaskId":"task-42","nGroupTaskId":42,"txtDisplayName":"Deploy","TASK_NAME":"Install","TASKID_PRODUCT_NAME":"Vendor","TASKID_PRODUCT_VERSION":"2.1","nVServerId":0,"nGroupId":%d,"strGroupName":"Restricted","nDestinationType":%d,"bApplyToSlaves":false,"nFinishedFailCount":2}}`, groupID, destination)
}

func httpTaskAccessRoute(t *testing.T, w http.ResponseWriter, _ *http.Request, call kscapitest.Call, groupID, eventGroupID int) bool {
	t.Helper()
	if workflowTaskAccessRouteHTTP(t, w, call, groupID, eventGroupID) {
		return true
	}
	switch call.Method {
	case "/api/v1.0/HostGroup.GroupIdGroups":
		writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
	case "/api/v1.0/HostGroup.GroupIdUnassigned":
		writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
	case "/api/v1.0/SrvView.ResetIterator":
		writeHTTPResponse(t, w, `{"wstrIteratorId":"saved-task-ref-search"}`)
	case "/api/v1.0/SrvView.GetRecordCount":
		writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
	case "/api/v1.0/SrvView.GetRecordRange":
		writeHTTPResponse(t, w, `{"pRecords":{"KLCSP_ITERATOR_ARRAY":[`+httpTaskAccessRow(groupID)+`]}}`)
	case "/api/v1.0/SrvView.ReleaseIterator":
		writeHTTPResponse(t, w, `{}`)
	default:
		return false
	}
	return true
}

func workflowTaskAccessRouteHTTP(t *testing.T, w http.ResponseWriter, call kscapitest.Call, groupID, eventGroupID int) bool {
	t.Helper()
	switch call.Method {
	case "/api/v1.0/Tasks.GetTaskGroup":
		writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d}`, groupID))
	case "/api/v1.0/Tasks.GetTask":
		writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"type":"params","value":{"TASK_UNIQUE_ID":"task-42","TASK_NAME":"Install","DisplayName":"Deploy","PRTS_TASK_GROUPID":%d}}}`, groupID))
	case "/api/v1.0/Tasks.GetTaskStatistics", "/api/v1.0/Tasks.GetTaskStatistics2":
		writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"2":1}}}`)
	case "/api/v1.0/Tasks.ResetHostIteratorForTaskStatusEx":
		writeHTTPResponse(t, w, `{"strHostIteratorId":"access-results"}`)
	case "/api/v1.0/Tasks.GetHostStatusRecordsCount":
		writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
	case "/api/v1.0/Tasks.GetHostStatusRecordRange":
		writeHTTPResponse(t, w, `{"PxgRetVal":1,"pParHostStatus":{"statuses":[`+sampleHostState+`]}}`)
	case "/api/v1.0/Tasks.ReleaseHostStatusIterator":
		writeHTTPResponse(t, w, `{}`)
	case "/api/v1.0/Tasks.GetTaskHistory":
		writeHTTPResponse(t, w, `{"strIteratorId":"access-history"}`)
	case "/api/v1.0/EventProcessing.GetRecordCount":
		writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
	case "/api/v1.0/EventProcessing.GetRecordRange":
		row := strings.Replace(sampleTaskEvent, `"KLVSRV_ID":0,`, fmt.Sprintf(`"KLVSRV_ID":0,"group_id":%d,`, eventGroupID), 1)
		writeHTTPResponse(t, w, `{"pParamsEvents":{"KLEVP_EVENT_RANGE_ARRAY":[`+row+`]}}`)
	case "/api/v1.0/EventProcessing.ReleaseIterator":
		writeHTTPResponse(t, w, `{}`)
	default:
		return false
	}
	return true
}

func newTaskAccessHTTPClient(t *testing.T, authorize adapter.Authorizer, groupID, eventGroupID int) (*adapter.Client, *kscapitest.Peer) {
	t.Helper()
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch r.URL.Path {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "task-access-session")
		case "/api/v1.0/Session.EndSession":
			writeHTTPResponse(t, w, `{}`)
		default:
			if !httpTaskAccessRoute(t, w, r, call, groupID, eventGroupID) {
				http.NotFound(w, r)
			}
		}
	})
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	client, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "task-access-generation", ReferenceKey: key,
		RootCAs: peer.CertPool(), ServiceMode: true, Authorize: authorize,
		Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("reader", "pw"), nil
		},
		Limits: adapter.Limits{Timeout: 5 * time.Second, CleanupTimeout: time.Second},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { closeHTTPTestClient(t, client) })
	return client, peer
}

func TestTaskReferenceCannotBypassRevokedGroupAccessOverHTTP(t *testing.T) {
	denied := false
	authorize := func(_ context.Context, intent adapter.Intent) error {
		if denied && intent.ResolvedGroupID != nil && *intent.ResolvedGroupID == 30 {
			return errors.New("group access revoked")
		}
		return nil
	}
	client, peer := newTaskAccessHTTPClient(t, authorize, 30, 30)
	limit := 1
	page, err := client.Tasks().Search(context.Background(), adapter.TaskSearch{PageRequest: adapter.PageRequest{Limit: &limit}})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("issue task reference before revocation: page=%+v err=%v", page, err)
	}
	path := "/v1/tasks/" + page.Items[0].Ref.String()
	handler := newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2)

	reads := []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodGet, path: path},
		{method: http.MethodGet, path: path + "/stats"},
		{method: http.MethodGet, path: path + "/stats2"},
		{method: http.MethodGet, path: path + "/group"},
		{method: http.MethodPost, path: path + "/results", body: `{}`},
		{method: http.MethodPost, path: path + "/history", body: sampleTimeRange},
	}
	request := func(tc struct {
		method string
		path   string
		body   string
	}) *httptest.ResponseRecorder {
		var response *httptest.ResponseRecorder
		if tc.method == http.MethodPost {
			response = workflowRequest(handler, tc.method, tc.path, tc.body)
		} else {
			response = perform(handler, tc.method, tc.path, bearerCanary)
		}
		return response
	}
	for _, tc := range reads {
		response := request(tc)
		if response.Code != http.StatusOK {
			t.Fatalf("%s %s before revocation = %d, want 200: %s", tc.method, tc.path, response.Code, response.Body.String())
		}
	}
	callCountBeforeRevocation := len(peer.Calls())
	denied = true
	for _, tc := range reads {
		response := request(tc)
		if response.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d, want concealed 404: %s", tc.method, tc.path, response.Code, response.Body.String())
		}
		for _, secret := range []string{"task-42", "Restricted", `"group_id":30`} {
			if strings.Contains(response.Body.String(), secret) {
				t.Errorf("revoked task response leaked %q", secret)
			}
		}
	}

	revokedCalls := peer.Calls()[callCountBeforeRevocation:]
	if countHTTPCalls(revokedCalls, "/api/v1.0/Tasks.GetTaskGroup") != 6 {
		t.Errorf("GetTaskGroup calls after revocation = %d, want one fresh lookup for each HTTP read", countHTTPCalls(revokedCalls, "/api/v1.0/Tasks.GetTaskGroup"))
	}
	for _, method := range []string{
		"/api/v1.0/Tasks.GetTask", "/api/v1.0/Tasks.GetTaskStatistics", "/api/v1.0/Tasks.GetTaskStatistics2",
		"/api/v1.0/Tasks.ResetHostIteratorForTaskStatusEx", "/api/v1.0/Tasks.GetTaskHistory",
	} {
		if countHTTPCalls(revokedCalls, method) != 0 {
			t.Errorf("%s ran after the current group check was denied", method)
		}
	}
}

func TestTaskReferenceReadsSupportNoGroupAndManagedRootOverHTTP(t *testing.T) {
	for _, groupID := range []int{-1, 0} {
		t.Run(fmt.Sprintf("group-%d", groupID), func(t *testing.T) {
			var resolved []int
			authorize := func(_ context.Context, intent adapter.Intent) error {
				if intent.ResolvedGroupID != nil {
					resolved = append(resolved, *intent.ResolvedGroupID)
				}
				return nil
			}
			client, peer := newTaskAccessHTTPClient(t, authorize, groupID, groupID)
			limit := 1
			page, err := client.Tasks().Search(context.Background(), adapter.TaskSearch{PageRequest: adapter.PageRequest{Limit: &limit}})
			if err != nil || len(page.Items) != 1 {
				t.Fatalf("issue task reference: page=%+v err=%v", page, err)
			}
			handler := newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2)
			path := "/v1/tasks/" + page.Items[0].Ref.String()
			reads := []struct {
				method string
				path   string
				body   string
			}{
				{method: http.MethodGet, path: path},
				{method: http.MethodGet, path: path + "/stats"},
				{method: http.MethodGet, path: path + "/stats2"},
				{method: http.MethodGet, path: path + "/group"},
				{method: http.MethodPost, path: path + "/results", body: `{}`},
				{method: http.MethodPost, path: path + "/history", body: sampleTimeRange},
			}
			for _, tc := range reads {
				var response *httptest.ResponseRecorder
				if tc.method == http.MethodPost {
					response = workflowRequest(handler, tc.method, tc.path, tc.body)
				} else {
					response = perform(handler, tc.method, tc.path, bearerCanary)
				}
				if response.Code != http.StatusOK {
					t.Errorf("%s %s = %d, want 200: %s", tc.method, tc.path, response.Code, response.Body.String())
				}
			}
			if countHTTPCalls(peer.Calls(), "/api/v1.0/Tasks.GetTaskGroup") != 6 {
				t.Errorf("GetTaskGroup calls = %d, want one per HTTP operation", countHTTPCalls(peer.Calls(), "/api/v1.0/Tasks.GetTaskGroup"))
			}
			if groupID == -1 {
				if len(resolved) != 0 {
					t.Errorf("no-group task used a fabricated group scope: %v", resolved)
				}
			} else {
				if len(resolved) != 8 {
					t.Errorf("resolved group checks = %v, want search, reads, and history record", resolved)
				}
				for _, got := range resolved {
					if got != 0 {
						t.Errorf("resolved group ID = %d, want valid managed root 0", got)
					}
				}
			}
		})
	}
}

func TestTaskHistoryKeepsPerRecordGroupAuthorizationOverHTTP(t *testing.T) {
	authorize := func(_ context.Context, intent adapter.Intent) error {
		if intent.ResolvedGroupID != nil && *intent.ResolvedGroupID == 31 {
			return errors.New("history record group is unavailable")
		}
		return nil
	}
	client, peer := newTaskAccessHTTPClient(t, authorize, 30, 31)
	taskRef, err := client.EncodeResourceRef(adapter.RefKindTask, "task-42")
	if err != nil {
		t.Fatalf("EncodeResourceRef: %v", err)
	}
	handler := newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 2, 2)

	response := workflowRequest(handler, http.MethodPost, "/v1/tasks/"+taskRef.String()+"/history", sampleTimeRange)
	if response.Code != http.StatusNotFound || countHTTPCalls(peer.Calls(), "/api/v1.0/Tasks.GetTaskGroup") != 1 {
		t.Fatalf("history record authorization HTTP %d: %s", response.Code, response.Body.String())
	}
	if countHTTPCalls(peer.Calls(), "/api/v1.0/Tasks.GetTaskHistory") != 1 || countHTTPCalls(peer.Calls(), "/api/v1.0/EventProcessing.ReleaseIterator") != 1 {
		t.Fatal("history did not check its record group and release the iterator")
	}
}
