package kscapiadapter_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func workflowTaskAccessRoute(t *testing.T, w http.ResponseWriter, call kscapitest.Call, groupID, eventGroupID int) bool {
	t.Helper()
	switch call.Method {
	case "/api/v1.0/Tasks.GetTaskGroup":
		writeResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d}`, groupID))
	case "/api/v1.0/Tasks.GetTask":
		writeResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"type":"params","value":{"TASK_UNIQUE_ID":"task-42","TASK_NAME":"Install","DisplayName":"Deploy","PRTS_TASK_GROUPID":%d}}}`, groupID))
	case "/api/v1.0/Tasks.GetTaskStatistics", "/api/v1.0/Tasks.GetTaskStatistics2":
		writeResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"2":1}}}`)
	case "/api/v1.0/Tasks.ResetHostIteratorForTaskStatusEx":
		writeResponse(t, w, `{"strHostIteratorId":"access-results"}`)
	case "/api/v1.0/Tasks.GetHostStatusRecordsCount":
		writeResponse(t, w, `{"PxgRetVal":1}`)
	case "/api/v1.0/Tasks.GetHostStatusRecordRange":
		writeResponse(t, w, `{"PxgRetVal":1,"pParHostStatus":{"statuses":[`+workflowHostResult+`]}}`)
	case "/api/v1.0/Tasks.ReleaseHostStatusIterator":
		writeResponse(t, w, `{}`)
	case "/api/v1.0/Tasks.GetTaskHistory":
		writeResponse(t, w, `{"strIteratorId":"access-history"}`)
	case "/api/v1.0/EventProcessing.GetRecordCount":
		writeResponse(t, w, `{"PxgRetVal":1}`)
	case "/api/v1.0/EventProcessing.GetRecordRange":
		row := strings.Replace(workflowTaskEvent, `"KLVSRV_ID":0,`, fmt.Sprintf(`"KLVSRV_ID":0,"group_id":%d,`, eventGroupID), 1)
		writeResponse(t, w, `{"pParamsEvents":{"KLEVP_EVENT_RANGE_ARRAY":[`+row+`]}}`)
	case "/api/v1.0/EventProcessing.ReleaseIterator":
		writeResponse(t, w, `{}`)
	default:
		return false
	}
	return true
}

func TestWorkflowTaskReadsRecheckCurrentGroupBeforeReturningData(t *testing.T) {
	for _, tc := range []struct {
		name       string
		read       func(*adapter.Client) error
		blockedRPC string
	}{
		{name: "group", read: func(c *adapter.Client) error {
			_, err := c.Tasks().GroupID(context.Background(), "task-42")
			return err
		}},
		{name: "card", read: func(c *adapter.Client) error { _, err := c.Tasks().Get(context.Background(), "task-42"); return err }, blockedRPC: "/api/v1.0/Tasks.GetTask"},
		{name: "stats", read: func(c *adapter.Client) error { _, err := c.Tasks().Stats(context.Background(), "task-42"); return err }, blockedRPC: "/api/v1.0/Tasks.GetTaskStatistics"},
		{name: "stats2", read: func(c *adapter.Client) error { _, err := c.Tasks().Stats2(context.Background(), "task-42"); return err }, blockedRPC: "/api/v1.0/Tasks.GetTaskStatistics2"},
		{name: "results", read: func(c *adapter.Client) error {
			_, err := c.Tasks().Results(context.Background(), "task-42", adapter.TaskResultQuery{})
			return err
		}, blockedRPC: "/api/v1.0/Tasks.ResetHostIteratorForTaskStatusEx"},
		{name: "history", read: func(c *adapter.Client) error {
			_, err := c.Tasks().History(context.Background(), "task-42", adapter.TaskHistoryQuery{From: "2026-12-29T04:30:00Z", Until: "2026-12-29T05:30:00Z"})
			return err
		}, blockedRPC: "/api/v1.0/Tasks.GetTaskHistory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolved := 0
			authorize := func(_ context.Context, intent adapter.Intent) error {
				if intent.ResolvedGroupID != nil {
					resolved++
					if *intent.ResolvedGroupID == 30 {
						return errors.New("group access revoked")
					}
				}
				return nil
			}
			c, peer := newWorkflowClient(t, workflowKey(t), authorize, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
				return workflowTaskAccessRoute(t, w, call, 30, 30)
			})
			defer closeAdapterClient(t, c)

			if err := tc.read(c); !isWorkflowCode(err, adapter.ErrNotFound) {
				t.Fatalf("read error = %v, want concealed not-found", err)
			}
			if resolved != 1 || count(peer.Calls(), "/api/v1.0/Tasks.GetTaskGroup") != 1 {
				t.Fatalf("current task group checks=%d, GetTaskGroup calls=%d", resolved, count(peer.Calls(), "/api/v1.0/Tasks.GetTaskGroup"))
			}
			if tc.blockedRPC != "" && count(peer.Calls(), tc.blockedRPC) != 0 {
				t.Fatalf("read proceeded after group denial: %s called", tc.blockedRPC)
			}
		})
	}
}

func TestWorkflowTaskReadsAllowUnassignedAndManagedRootTasks(t *testing.T) {
	for _, groupID := range []int{-1, 0} {
		t.Run(fmt.Sprintf("group-%d", groupID), func(t *testing.T) {
			var resolved []int
			authorize := func(_ context.Context, intent adapter.Intent) error {
				if intent.ResolvedGroupID != nil {
					resolved = append(resolved, *intent.ResolvedGroupID)
				}
				return nil
			}
			c, peer := newWorkflowClient(t, workflowKey(t), authorize, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
				return workflowTaskAccessRoute(t, w, call, groupID, groupID)
			})
			defer closeAdapterClient(t, c)

			if got, err := c.Tasks().GroupID(context.Background(), "task-42"); err != nil || got != int64(groupID) {
				t.Fatalf("GroupID = %d, %v; want %d", got, err, groupID)
			}
			if _, err := c.Tasks().Get(context.Background(), "task-42"); err != nil {
				t.Fatalf("Get: %v", err)
			}
			if _, err := c.Tasks().Stats(context.Background(), "task-42"); err != nil {
				t.Fatalf("Stats: %v", err)
			}
			if _, err := c.Tasks().Stats2(context.Background(), "task-42"); err != nil {
				t.Fatalf("Stats2: %v", err)
			}
			if _, err := c.Tasks().Results(context.Background(), "task-42", adapter.TaskResultQuery{}); err != nil {
				t.Fatalf("Results: %v", err)
			}
			if _, err := c.Tasks().History(context.Background(), "task-42", adapter.TaskHistoryQuery{From: "2026-12-29T04:30:00Z", Until: "2026-12-29T05:30:00Z"}); err != nil {
				t.Fatalf("History: %v", err)
			}

			if groupID == -1 {
				if len(resolved) != 0 {
					t.Fatalf("unassigned task used a fabricated group scope: %v", resolved)
				}
			} else {
				if len(resolved) != 7 {
					t.Fatalf("resolved group checks = %v, want one per read and one per history record", resolved)
				}
				for _, got := range resolved {
					if got != 0 {
						t.Fatalf("resolved group ID = %d, want valid managed root 0", got)
					}
				}
			}
			if count(peer.Calls(), "/api/v1.0/Tasks.GetTaskGroup") != 6 {
				t.Fatalf("GetTaskGroup calls = %d, want one per operation", count(peer.Calls(), "/api/v1.0/Tasks.GetTaskGroup"))
			}
		})
	}
}

func TestWorkflowTaskHistoryChecksRecordGroupIndependently(t *testing.T) {
	var resolved []int
	authorize := func(_ context.Context, intent adapter.Intent) error {
		if intent.ResolvedGroupID != nil {
			resolved = append(resolved, *intent.ResolvedGroupID)
			if *intent.ResolvedGroupID == 31 {
				return errors.New("history record group access revoked")
			}
		}
		return nil
	}
	c, peer := newWorkflowClient(t, workflowKey(t), authorize, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		return workflowTaskAccessRoute(t, w, call, 30, 31)
	})
	defer closeAdapterClient(t, c)

	page, err := c.Tasks().History(context.Background(), "task-42", adapter.TaskHistoryQuery{From: "2026-12-29T04:30:00Z", Until: "2026-12-29T05:30:00Z"})
	if !isWorkflowCode(err, adapter.ErrNotFound) || len(page.Items) != 0 {
		t.Fatalf("history record from revoked group leaked: page=%+v err=%v", page, err)
	}
	if len(resolved) != 2 || resolved[0] != 30 || resolved[1] != 31 {
		t.Fatalf("resolved history groups = %v, want task group then record group", resolved)
	}
	if count(peer.Calls(), "/api/v1.0/EventProcessing.ReleaseIterator") != 1 {
		t.Fatal("history iterator was not released after record group denial")
	}
}

func TestWorkflowTaskReadGroupCheckUsesTheOperationRPCBudget(t *testing.T) {
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch r.URL.Path {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "workflow-session")
		case "/api/v1.0/Session.EndSession":
			writeResponse(t, w, `{}`)
		default:
			workflowTaskAccessRoute(t, w, call, 30, 30)
		}
	})
	c, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: workflowGeneration, ReferenceKey: workflowKey(t),
		RootCAs: peer.CertPool(), ServiceMode: true, Authorize: allowAllIntents,
		Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("reader", "pw"), nil
		},
		Limits: adapter.Limits{MaxRPCs: 3},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer closeAdapterClient(t, c)

	if _, err := c.Tasks().Get(context.Background(), "task-42"); !isWorkflowCode(err, adapter.ErrBudgetExceeded) {
		t.Fatalf("Get with one available RPC returned %v, want shared budget exhaustion", err)
	}
	if count(peer.Calls(), "/api/v1.0/Tasks.GetTaskGroup") != 1 || count(peer.Calls(), "/api/v1.0/Tasks.GetTask") != 0 {
		t.Fatalf("task group/card calls = %d/%d; group recheck must consume the read operation budget", count(peer.Calls(), "/api/v1.0/Tasks.GetTaskGroup"), count(peer.Calls(), "/api/v1.0/Tasks.GetTask"))
	}
}
