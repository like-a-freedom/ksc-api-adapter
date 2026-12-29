package kscapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestGetTaskRejectsExplicitMismatchedID(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		bad  bool
	}{
		{name: "matching ID", body: `{"PxgRetVal":{"TASK_UNIQUE_ID":"105","TASK_NAME":"Install"}}`},
		{name: "ID omitted by KSC", body: `{"PxgRetVal":{"TASK_NAME":"Install"}}`},
		{name: "different explicit ID", body: `{"PxgRetVal":{"TASK_UNIQUE_ID":"106","TASK_NAME":"Install"}}`, bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, peer := routesClient(t, map[string]ktest.HandlerFunc{
				"Session.StartSession": sessionStartHandler(t, "task-identity-session"),
				"Tasks.GetTask": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
					_, _ = w.Write([]byte(tc.body))
				},
			}, time.Now)
			defer func() { _ = client.Close(context.Background()) }()

			got, err := client.GetTask(context.Background(), newBudget(), "105")
			if tc.bad {
				if !errors.Is(err, ErrMalformedResponse) || got.ID != "" {
					t.Fatalf("GetTask returned %+v, %v; want malformed response and no task", got, err)
				}
			} else if err != nil || got.ID != "105" && got.ID != "" {
				t.Fatalf("GetTask returned %+v, %v", got, err)
			}
			calls := peer.Calls()
			var requested bool
			for _, call := range calls {
				if strings.HasSuffix(call.Method, "/Tasks.GetTask") && strings.Contains(string(call.Body), `"strTask":"105"`) {
					requested = true
				}
			}
			if !requested {
				t.Fatalf("GetTask did not request the exact task ID 105: %+v", calls)
			}
		})
	}
}
