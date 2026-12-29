package kscapiadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestDeploymentRunUsesReadScopeAndExecuteCapabilityForCurrentGroup(t *testing.T) {
	var runCalls, dataCalls int
	var subgroupsUnavailable, taskGroupMismatch bool
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch r.URL.Path {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "deployment-run-session")
		case "/api/v1.0/Session.EndSession", "/api/v1.0/ChunkAccessor.Release":
			writeDeploymentResponse(t, w, `{}`)
		case "/api/v1.0/Tasks.GetTaskGroup":
			writeDeploymentResponse(t, w, `{"PxgRetVal":30}`)
		case "/api/v1.0/Tasks.GetTask":
			writeDeploymentResponse(t, w, `{"PxgRetVal":{"TASK_UNIQUE_ID":"task-1","TASK_NAME":"Remote Deinstallation","DisplayName":"LABD29 removal","TASK_PRODUCT_NAME":"Product","TASK_VERSION":"1.0"}}`)
		case "/api/v1.0/Tasks.GetTaskData":
			dataCalls++
			if taskGroupMismatch {
				writeDeploymentResponse(t, w, `{"PxgRetVal":{"TASKSCH_TYPE":0,"TASK_INFO_PARAMS":{"DisplayName":"LABD29 removal","PRTS_TASK_GROUPID":-1,"HostList":[{"HostName":"host-1"}]},"TASK_ADDITIONAL_PARAMS":{"ProductName":"LABD29 Marker","ProductVersion":"1.0","UninstallType":0,"IsInvUserDefinedUninstall":false}}}`)
				return
			}
			writeDeploymentResponse(t, w, `{"PxgRetVal":{"TASKSCH_TYPE":0,"TASK_INFO_PARAMS":{"DisplayName":"LABD29 removal","PRTS_TASK_GROUPID":30,"PRTS_TASK_PROHIBITED_FOR_SUBGROUPS":false,"PRTS_EXCEPT_GROUPIDS":[]},"TASK_ADDITIONAL_PARAMS":{"ProductName":"LABD29 Marker","ProductVersion":"1.0","UninstallType":0,"IsInvUserDefinedUninstall":false}}}`)
		case "/api/v1.0/Tasks.GetTaskStartEvent":
			writeDeploymentResponse(t, w, `{"PxgRetVal":{"EVENT_TYPE":"PRTS_EVENT_NONE"}}`)
		case "/api/v1.0/Tasks.GetTaskStatistics2":
			writeDeploymentResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"2":0,"32":0,"64":0}}}`)
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeDeploymentResponse(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeDeploymentResponse(t, w, `{"PxgRetVal":1}`)
		case "/api/v1.0/HostGroup.GetSubgroups":
			if subgroupsUnavailable {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			writeDeploymentResponse(t, w, `{"PxgRetVal":null}`)
		case "/api/v1.0/HostGroup.FindHosts":
			var request struct {
				Params map[string]any `json:"pParams"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode FindHosts request: %v", err)
			}
			if request.Params["KLGRP_HST_ROWS_COUNT_LIMIT"] != float64(100001) {
				t.Errorf("count RowsLimit = %v, want 100001", request.Params["KLGRP_HST_ROWS_COUNT_LIMIT"])
			}
			writeDeploymentResponse(t, w, `{"PxgRetVal":105,"strAccessor":"deployment-count"}`)
		case "/api/v1.0/Tasks.RunTask":
			runCalls++
			writeDeploymentResponse(t, w, `{}`)
		default:
			t.Errorf("unexpected KSC method %s (%s)", call.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	policy, err := NewCapabilityPolicy(CapabilityPolicyConfig{
		TargetGeneration: "deployment-run-generation",
		AllowedImpacts:   []Impact{ImpactRead, ImpactExecute},
	})
	if err != nil {
		t.Fatal(err)
	}
	key, err := NewReferenceKey([]byte(strings.Repeat("d", 32)))
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "deployment-run-generation", ReferenceKey: key,
		RootCAs: peer.CertPool(), CapabilityPolicy: policy,
		Credentials: func(context.Context) (Credentials, error) { return PasswordCredentials("reader", "pw"), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(context.Background()); err != nil {
			t.Errorf("close client: %v", err)
		}
	})
	ref, err := client.EncodeResourceRef(RefKindTask, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	targetRef, err := encodeDeviceRef(key, client.generation, "host-1", "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := client.Deployments().PreviewTaskRun(context.Background(), ref, DeploymentRunInput{AssignmentMode: "existing_assignment"})
	if err != nil || !preview.CanRun || !preview.WouldBeAllowed || preview.Task.Assignment.VisibleDeviceCount == nil || *preview.Task.Assignment.VisibleDeviceCount != 105 {
		t.Fatalf("group run preview = %+v, err=%v", preview, err)
	}
	if err := client.Deployments().RunTask(context.Background(), ref, DeploymentRunInput{AssignmentMode: "existing_assignment"}, preview.ETag); err != nil {
		t.Fatalf("group run with fresh preview and matching CapabilityPolicy: %v", err)
	}
	if runCalls != 1 || dataCalls < 2 {
		t.Fatalf("RunTask calls=%d, task data reads=%d; want one run after fresh reads", runCalls, dataCalls)
	}

	subgroupsUnavailable = true
	blocked, err := client.Deployments().PreviewTaskRun(context.Background(), ref, DeploymentRunInput{AssignmentMode: "existing_assignment"})
	if err != nil || blocked.CanRun || blocked.BlockingReason != "assignment_not_verifiable" {
		t.Fatalf("unavailable group tree preview = %+v, err=%v", blocked, err)
	}
	taskGroupMismatch = true
	_, err = client.Deployments().PreviewTaskRun(context.Background(), ref, DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: []DeviceRef{targetRef}})
	var precondition *Error
	if !errors.As(err, &precondition) || precondition.Code != ErrPreconditionFailed {
		t.Fatalf("contradictory task group assignment error = %v, want precondition failure", err)
	}
	if runCalls != 1 {
		t.Fatalf("blocked assignment dispatched %d additional task runs", runCalls-1)
	}

	calls := peer.Calls()
	for _, call := range calls {
		if strings.HasSuffix(call.Method, "/HostGroup.FindHosts") && !strings.Contains(string(call.Body), `"KLGRP_HST_ROWS_COUNT_LIMIT":100001`) {
			t.Fatalf("group count did not request the bounded full count window: %s", call.Body)
		}
	}
}

func TestDeploymentTaskGroupDeniedBeforeTaskDataRead(t *testing.T) {
	var dataCalls int
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, _ kscapitest.Call) {
		switch r.URL.Path {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "deployment-acl-session")
		case "/api/v1.0/Session.EndSession":
			writeDeploymentResponse(t, w, `{}`)
		case "/api/v1.0/Tasks.GetTaskGroup":
			writeDeploymentResponse(t, w, `{"PxgRetVal":30}`)
		case "/api/v1.0/Tasks.GetTaskData":
			dataCalls++
			writeDeploymentResponse(t, w, `{}`)
		default:
			http.NotFound(w, r)
		}
	})
	key, err := NewReferenceKey([]byte(strings.Repeat("e", 32)))
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "deployment-acl-generation", ReferenceKey: key, RootCAs: peer.CertPool(),
		Authorize: func(_ context.Context, intent Intent) error {
			if intent.Operation == OpGetTaskDeployment && intent.ResolvedGroupID != nil && *intent.ResolvedGroupID == 30 {
				return errors.New("group access revoked")
			}
			return nil
		},
		Credentials: func(context.Context) (Credentials, error) { return PasswordCredentials("reader", "pw"), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(context.Background()); err != nil {
			t.Errorf("close client: %v", err)
		}
	})
	ref, err := client.EncodeResourceRef(RefKindTask, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Deployments().Task(context.Background(), ref)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != ErrNotFound {
		t.Fatalf("deployment task denied by current group ACL: err=%v, want concealed not-found", err)
	}
	if dataCalls != 0 {
		t.Fatalf("GetTaskData calls after current-group denial = %d, want zero", dataCalls)
	}
}

func TestTaskControlsAuthorizeCurrentGroupForExecution(t *testing.T) {
	cases := []struct {
		name      string
		operation Operation
		method    string
		control   func(*Tasks) error
	}{
		{name: "suspend", operation: OpSuspendTask, method: "/api/v1.0/Tasks.SuspendTask", control: func(tasks *Tasks) error { return tasks.Suspend(context.Background(), "task-1") }},
		{name: "resume", operation: OpResumeTask, method: "/api/v1.0/Tasks.ResumeTask", control: func(tasks *Tasks) error { return tasks.Resume(context.Background(), "task-1") }},
		{name: "cancel", operation: OpCancelTask, method: "/api/v1.0/Tasks.CancelTask", control: func(tasks *Tasks) error { return tasks.Cancel(context.Background(), "task-1") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var controlCalls int
			peer := kscapitest.NewPeer(t)
			peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, _ kscapitest.Call) {
				switch r.URL.Path {
				case "/api/v1.0/Session.StartSession":
					kscapitest.WriteSession(t, w, "task-control-session")
				case "/api/v1.0/Session.EndSession":
					writeDeploymentResponse(t, w, `{}`)
				case "/api/v1.0/Tasks.GetTaskGroup":
					writeDeploymentResponse(t, w, `{"PxgRetVal":30}`)
				case tc.method:
					controlCalls++
					writeDeploymentResponse(t, w, `{}`)
				default:
					http.NotFound(w, r)
				}
			})
			key, err := NewReferenceKey([]byte(strings.Repeat("f", 32)))
			if err != nil {
				t.Fatal(err)
			}
			client, err := NewClient(Config{
				Endpoint: peer.Endpoint(), TargetGeneration: "task-control-generation", ReferenceKey: key, RootCAs: peer.CertPool(),
				Authorize: func(_ context.Context, intent Intent) error {
					if intent.Operation == tc.operation && intent.ResolvedGroupID != nil {
						return errors.New("write access revoked for current group")
					}
					return nil
				},
				Credentials: func(context.Context) (Credentials, error) { return PasswordCredentials("reader", "pw"), nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := client.Close(context.Background()); err != nil {
					t.Errorf("close client: %v", err)
				}
			})
			err = tc.control(client.Tasks())
			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Code != ErrNotFound {
				t.Fatalf("control error = %v, want concealed write-scope denial", err)
			}
			if controlCalls != 0 {
				t.Fatalf("control RPC dispatched %d times after current-group denial", controlCalls)
			}
		})
	}
}

func writeDeploymentResponse(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := fmt.Fprint(w, body); err != nil {
		t.Errorf("write response: %v", err)
	}
}
