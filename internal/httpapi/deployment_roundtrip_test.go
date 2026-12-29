package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const (
	deploymentTestHost     = "confirmed-linux-01"
	deploymentTestInstance = "agent-installation-01"
	deploymentTestTaskID   = "manual-installation-42"
	deploymentTestName     = "Install Linux endpoint"
)

type deploymentRoundTripHTTP struct {
	h                  *Handler
	client             *adapter.Client
	peer               *kscapitest.Peer
	packageRef         adapter.ResourceRef
	deviceRef          adapter.DeviceRef
	packageDrift       atomic.Bool
	taskGroupSet       atomic.Bool
	taskGroupID        atomic.Int64
	omitTaskGroupID    atomic.Bool
	secondSavedPackage atomic.Bool
	deviceGroupID      atomic.Int64
	chunkReads         atomic.Int64
	driftOnChunkRead   atomic.Int64
	driftDeviceGroupID atomic.Int64
	stats2JSON         atomic.Value
}

func newDeploymentRoundTripHTTP(t *testing.T, ops ...string) *deploymentRoundTripHTTP {
	t.Helper()
	return newDeploymentRoundTripHTTPWithAuthorize(t, nil, ops...)
}

func newDeploymentRoundTripHTTPWithAuthorize(t *testing.T, authorize func(context.Context, adapter.Intent) error, ops ...string) *deploymentRoundTripHTTP {
	t.Helper()

	lab := &deploymentRoundTripHTTP{}
	override := func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/PackagesApi.GetPackageInfo2":
			version := "12.2"
			if lab.packageDrift.Load() {
				version = "12.3"
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLPKG_NPI_NAME":"linux-endpoint","KLPKG_NPI_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","KLPKG_NPI_PRODUCT_VERSION":"`+version+`","KLPKG_NPI_EXTRA_DATA":{"KLPKG_PLATFORM":6,"KLPKG_TYPE":1,"KLPKG_PRD_TYPE":2,"KLPKG_FORMAT":1}}}}`)
		case "/api/v1.0/HostGroup.GetHostInfo":
			groupID := strconv.FormatInt(lab.deviceGroupID.Load(), 10)
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"`+deploymentTestHost+`","KLHST_INSTANCEID":"`+deploymentTestInstance+`","KLVSRV_ID":0,"KLHST_WKS_GROUPID":`+groupID+`,"KLHST_WKS_DN":"Linux endpoint"}}`)
		case "/api/v1.0/HostGroup.FindHosts":
			if !strings.Contains(string(call.Body), deploymentTestHost) {
				t.Errorf("FindHosts did not request confirmed target: %s", call.Body)
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":1,"strAccessor":"deployment-targets"}`)
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			readNum := lab.chunkReads.Add(1)
			groupID := lab.deviceGroupID.Load()
			if driftAt := lab.driftOnChunkRead.Load(); driftAt > 0 && readNum >= driftAt {
				groupID = lab.driftDeviceGroupID.Load()
			}
			kscapitest.WriteChunk(t, w, []map[string]any{{
				"KLHST_WKS_HOSTNAME": deploymentTestHost,
				"KLHST_INSTANCEID":   deploymentTestInstance,
				"KLVSRV_ID":          0,
				"KLHST_WKS_GROUPID":  groupID,
				"KLHST_WKS_DN":       "Linux endpoint",
				"KLHST_WKS_OS_NAME":  "Linux",
				"KLHST_WKS_PTYPE":    6,
				"KLHST_WKS_STATUS":   4,
			}})
		case "/api/v1.0/ChunkAccessor.Release":
			writeHTTPResponse(t, w, `{}`)
		case "/api/v1.0/Tasks.AddTask":
			writeHTTPResponse(t, w, `{"PxgRetVal":"`+deploymentTestTaskID+`"}`)
		case "/api/v1.0/Tasks.GetTaskGroup":
			groupID := int64(-1)
			if lab.taskGroupSet.Load() {
				groupID = lab.taskGroupID.Load()
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":`+strconv.FormatInt(groupID, 10)+`}`)
		case "/api/v1.0/Tasks.GetTask":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"TASK_UNIQUE_ID":"`+deploymentTestTaskID+`","TASK_NAME":"Remote Installation","DisplayName":"`+deploymentTestName+`","TASKID_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","TASKID_VERSION":"12.2"}}`)
		case "/api/v1.0/Tasks.GetTaskData":
			switch {
			case lab.omitTaskGroupID.Load():
				writeHTTPResponse(t, w, deploymentFixedTaskDataWithoutGroupID)
			case lab.secondSavedPackage.Load():
				writeHTTPResponse(t, w, deploymentManualTaskDataWithSecondPackage)
			default:
				writeHTTPResponse(t, w, deploymentManualTaskData)
			}
		case "/api/v1.0/Tasks.GetTaskStartEvent":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"EVENT_TYPE":"PRTS_EVENT_NONE"}}`)
		case "/api/v1.0/Tasks.GetTaskStatistics2":
			if custom, ok := lab.stats2JSON.Load().(string); ok && custom != "" {
				writeHTTPResponse(t, w, custom)
			} else {
				writeHTTPResponse(t, w, `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":0,"16":0,"32":0,"64":0,"KLTSK_NEED_RBT_CNT":0,"GNRL_COMPLETED_PERCENT":0}}`)
			}
		case "/api/v1.0/Tasks.RunTask":
			writeHTTPResponse(t, w, `{}`)
		default:
			return false
		}
		return true
	}
	var (
		h      *Handler
		client *adapter.Client
		peer   *kscapitest.Peer
		key    adapter.ReferenceKey
		err    error
	)
	if authorize == nil {
		h, client, peer, key = administrationPeer(t, override, ops...)
	} else {
		peer = kscapitest.NewPeer(t)
		peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
			if override(w, r, call) {
				return
			}
			switch call.Method {
			case "/api/v1.0/Session.StartSession":
				kscapitest.WriteSession(t, w, "test-workflow")
			case "/api/v1.0/Session.EndSession", "/api/v1.0/ChunkAccessor.Release":
				writeHTTPResponse(t, w, `{}`)
			case "/api/v1.0/HostGroup.GroupIdGroups":
				writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
			case "/api/v1.0/HostGroup.GroupIdUnassigned":
				writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
			case "/api/v1.0/HostGroup.GetGroupInfoEx":
				var in struct {
					ID int `json:"nGroupId"`
				}
				if decodeErr := json.Unmarshal(call.Body, &in); decodeErr != nil {
					t.Error(decodeErr)
				}
				writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"id":%d,"parentId":-1,"name":"Group %d","KLGRP_CHLDGRP_CNT":0,"KLGRP_CHLDHST_CNT":0}}`, in.ID, in.ID))
			default:
				http.NotFound(w, r)
			}
		})
		key, err = adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
		if err != nil {
			t.Fatal(err)
		}
		policy, policyErr := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
			TargetGeneration: workflowScope, AllowOperations: ops,
			RequireIfMatchFor: []adapter.Impact{adapter.ImpactUpdate, adapter.ImpactDestructive},
		})
		if policyErr != nil {
			t.Fatal(policyErr)
		}
		client, err = adapter.NewClient(adapter.Config{
			Endpoint:         peer.Endpoint(),
			TargetGeneration: workflowScope,
			ReferenceKey:     key,
			RootCAs:          peer.CertPool(),
			Credentials: func(context.Context) (adapter.Credentials, error) {
				return adapter.PasswordCredentials("http-test-user", passwordCanary), nil
			},
			Authorize: func(ctx context.Context, intent adapter.Intent) error {
				if authErr := policy.Authorize(ctx, intent); authErr != nil {
					return authErr
				}
				return authorize(ctx, intent)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { closeHTTPTestClient(t, client) })
		h, err = NewHandler(HandlerConfig{Client: client, BearerToken: bearerCanary, MaxInFlight: 4, MaxQueue: 4, Policy: policy, Logger: slog.New(slog.DiscardHandler)})
		if err != nil {
			t.Fatal(err)
		}
	}
	lab.h, lab.client, lab.peer = h, client, peer
	lab.packageRef, err = client.EncodeIntResourceRef(adapter.RefKindPackage, 19)
	if err != nil {
		t.Fatalf("EncodeIntResourceRef(package): %v", err)
	}
	lab.deviceRef = makeSignedTestDeviceRef(t, key, workflowScope, deploymentTestHost, deploymentTestInstance)
	return lab
}

const deploymentManualTaskData = `{"PxgRetVal":{"TASKSCH_TYPE":0,"TASK_INFO_PARAMS":{"DisplayName":"Install Linux endpoint","PRTS_TASK_GROUPID":-1,"PRTS_TASK_TARGET_COMPUTERS_TYPE":1,"klprts-TaskScheduleSubtype":256,"HostList":[{"type":"params","value":{"HostName":"confirmed-linux-01","Preliminary":false}}]},"TASK_ADDITIONAL_PARAMS":{"KLTSKDPL_PACKAGE_PRODUCT":19,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}}}`

const deploymentManualTaskDataWithSecondPackage = `{"PxgRetVal":{"TASKSCH_TYPE":0,"TASK_INFO_PARAMS":{"DisplayName":"Install Linux endpoint","PRTS_TASK_GROUPID":-1,"PRTS_TASK_TARGET_COMPUTERS_TYPE":1,"klprts-TaskScheduleSubtype":256,"HostList":[{"type":"params","value":{"HostName":"confirmed-linux-01","Preliminary":false}}]},"TASK_ADDITIONAL_PARAMS":{"KLTSKDPL_PACKAGE_PRODUCT":19,"KLTSKDPL_PACKAGE_NAGENT":20,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}}}`

const deploymentFixedTaskDataWithoutGroupID = `{"PxgRetVal":{"TASKSCH_TYPE":0,"TASK_INFO_PARAMS":{"DisplayName":"Install Linux endpoint","PRTS_TASK_TARGET_COMPUTERS_TYPE":1,"klprts-TaskScheduleSubtype":256,"HostList":[{"type":"params","value":{"HostName":"confirmed-linux-01","Preliminary":false}}]},"TASK_ADDITIONAL_PARAMS":{"KLTSKDPL_PACKAGE_PRODUCT":19,"KLTSK_RI_CHECK_OS":true,"KLTSK_RI_USE_NAGENT":true,"KLTSK_RI_USE_SHARE":false,"KLTSK_RI_USE_SHARE_SRV":false,"KLTSK_RI_USE_SHARE_UA":false,"KLTSK_RU_REBOOT_IMMEDIATELY":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":false,"KLTSK_RU_FORCE_APPS_CLOSED":false,"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD":0,"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":0}}}`

func deploymentRequestWithIfMatch(h http.Handler, method, path, body, ifMatch string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+bearerCanary)
	req.Header.Set("Content-Type", "application/json")
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func (lab *deploymentRoundTripHTTP) input() adapter.ManualInstallationInput {
	return adapter.ManualInstallationInput{PackageRef: lab.packageRef, Name: deploymentTestName, TargetRefs: []adapter.DeviceRef{lab.deviceRef}}
}

func TestDeploymentManualInstallationHTTPRoundTripCreatesOnceAndStaysManual(t *testing.T) {
	lab := newDeploymentRoundTripHTTP(t,
		"deployments.install.create", "tasks.deployment.get", "devices.get", "packages.deployment.get",
	)
	body := jsonBody(t, lab.input())

	preview := workflowRequest(lab.h, http.MethodPost, "/v1/deployments/install/preview", body)
	if preview.Code != http.StatusOK {
		t.Fatalf("manual installation preview = %d: %s", preview.Code, preview.Body.String())
	}
	var previewBody struct {
		ETag           string `json:"etag"`
		CanCreate      bool   `json:"can_create"`
		WouldBeAllowed bool   `json:"would_be_allowed"`
		BlockingReason string `json:"blocking_reason"`
		Package        struct {
			Platform       string `json:"platform"`
			Product        string `json:"product"`
			ProductVersion string `json:"product_version"`
		} `json:"package"`
		Targets []struct {
			Ref            string `json:"ref"`
			Platform       string `json:"platform"`
			AgentInstalled *bool  `json:"agent_installed"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil {
		t.Fatalf("decode manual installation preview: %v", err)
	}
	if previewBody.ETag == "" || !previewBody.CanCreate || !previewBody.WouldBeAllowed || previewBody.BlockingReason != "" {
		t.Fatalf("compatible package and confirmed PC did not produce an allowed plan: %s", preview.Body.String())
	}
	if previewBody.Package.Platform != "linux" || previewBody.Package.Product == "" || previewBody.Package.ProductVersion != "12.2" || len(previewBody.Targets) != 1 {
		t.Fatalf("preview lost package or target identity: %s", preview.Body.String())
	}
	if previewBody.Targets[0].Ref != lab.deviceRef.String() || previewBody.Targets[0].Platform != "linux" || previewBody.Targets[0].AgentInstalled == nil || !*previewBody.Targets[0].AgentInstalled {
		t.Fatalf("preview did not confirm the exact Linux target and installed agent: %s", preview.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 0 {
		t.Fatalf("preview called Tasks.AddTask %d times", got)
	}

	createCallStart := len(lab.peer.Calls())
	created := deploymentRequestWithIfMatch(lab.h, http.MethodPost, "/v1/deployments/install", body, previewBody.ETag)
	if created.Code != http.StatusCreated {
		createCalls := lab.peer.Calls()[createCallStart:]
		t.Fatalf("manual installation with preview If-Match = %d after %d KSC calls (%d AddTask, %d FindHosts, %d GetItemsChunk): %s", created.Code, len(createCalls), countHTTPCalls(createCalls, "/api/v1.0/Tasks.AddTask"), countHTTPCalls(createCalls, "/api/v1.0/HostGroup.FindHosts"), countHTTPCalls(createCalls, "/api/v1.0/ChunkAccessor.GetItemsChunk"), created.Body.String())
	}
	var createdBody struct {
		Ref              string `json:"ref"`
		State            string `json:"state"`
		Schedule         string `json:"schedule"`
		StartRequested   *bool  `json:"start_requested"`
		ExecutionHistory string `json:"execution_history"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createdBody); err != nil {
		t.Fatalf("decode manual installation response: %v", err)
	}
	if createdBody.Ref == "" || createdBody.State != "created_not_started" || createdBody.Schedule != "manual" ||
		createdBody.StartRequested == nil || *createdBody.StartRequested || createdBody.ExecutionHistory != "none_observed" {
		t.Fatalf("creation response did not confirm a manual non-started task with no observed history: %s", created.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 1 {
		t.Fatalf("Tasks.AddTask calls = %d, want exactly one", got)
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("manual installation automatically called Tasks.RunTask %d times", got)
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.SetTaskStartEvent"); got != 0 {
		t.Fatalf("manual installation configured an automatic start event %d times", got)
	}

	var taskRef adapter.ResourceRef
	taskRef, err := adapter.ParseResourceRef(createdBody.Ref)
	if err != nil {
		t.Fatalf("parse created task ref: %v", err)
	}
	reread := workflowRequest(lab.h, http.MethodGet, "/v1/tasks/"+taskRef.String()+"/deployment", "")
	if reread.Code != http.StatusOK {
		t.Fatalf("created task deployment reread = %d: %s", reread.Code, reread.Body.String())
	}
	var rereadBody struct {
		Name     string `json:"name"`
		Effect   string `json:"effect"`
		Schedule struct {
			Mode      string `json:"mode"`
			EventMode string `json:"event_mode"`
		} `json:"schedule"`
		Assignment struct {
			Kind         string `json:"kind"`
			Verified     *int   `json:"verified_count"`
			IdentityGood bool   `json:"identity_verified"`
		} `json:"assignment"`
	}
	if err := json.Unmarshal(reread.Body.Bytes(), &rereadBody); err != nil {
		t.Fatalf("decode reread deployment: %v", err)
	}
	if rereadBody.Name != deploymentTestName || rereadBody.Effect != "installation" || rereadBody.Schedule.Mode != "manual" || rereadBody.Schedule.EventMode != "none" {
		t.Fatalf("created task reread did not preserve manual install settings: %s", reread.Body.String())
	}
	if rereadBody.Assignment.Kind != "fixed_devices" || rereadBody.Assignment.Verified == nil || *rereadBody.Assignment.Verified != 1 || !rereadBody.Assignment.IdentityGood {
		t.Fatalf("created task reread did not verify the single fixed target: %s", reread.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("manual task reread called Tasks.RunTask %d times", got)
	}
}

func TestDeploymentManualInstallationReturnsOutcomeUnknownOnSecondSavedPackage(t *testing.T) {
	lab := newDeploymentRoundTripHTTP(t,
		"deployments.install.create", "tasks.deployment.get", "devices.get", "packages.deployment.get",
	)
	lab.secondSavedPackage.Store(true)
	body := jsonBody(t, lab.input())

	preview := workflowRequest(lab.h, http.MethodPost, "/v1/deployments/install/preview", body)
	if preview.Code != http.StatusOK {
		t.Fatalf("manual installation preview = %d: %s", preview.Code, preview.Body.String())
	}
	var previewBody struct {
		ETag      string `json:"etag"`
		CanCreate bool   `json:"can_create"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil {
		t.Fatalf("decode manual installation preview: %v", err)
	}
	if previewBody.ETag == "" || !previewBody.CanCreate {
		t.Fatalf("preview did not allow installation: %s", preview.Body.String())
	}

	created := deploymentRequestWithIfMatch(lab.h, http.MethodPost, "/v1/deployments/install", body, previewBody.ETag)
	if created.Code != http.StatusBadGateway {
		t.Fatalf("manual installation with second saved package = %d, want 502: %s", created.Code, created.Body.String())
	}
	var problem struct {
		Code      string `json:"code"`
		Outcome   string `json:"outcome"`
		Reconcile struct {
			Method string `json:"method"`
			Href   string `json:"href"`
		} `json:"reconcile"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode problem response: %v", err)
	}
	if problem.Code != "outcome_unknown" || problem.Outcome != "unknown" {
		t.Fatalf("problem code/outcome = %q/%q, want outcome_unknown/unknown: %s", problem.Code, problem.Outcome, created.Body.String())
	}
	taskRef, err := lab.client.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
	if err != nil {
		t.Fatalf("EncodeResourceRef(task): %v", err)
	}
	wantHref := "/v1/tasks/" + taskRef.String() + "/deployment"
	if problem.Reconcile.Method != http.MethodGet || problem.Reconcile.Href != wantHref {
		t.Fatalf("reconcile = %+v, want GET %s: %s", problem.Reconcile, wantHref, created.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 1 {
		t.Fatalf("Tasks.AddTask calls = %d, want exactly 1", got)
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("Tasks.RunTask calls = %d, want 0", got)
	}
}

func TestDeploymentManualInstallationReceiptDistinguishesExecutionHistory(t *testing.T) {
	cases := []struct {
		name           string
		stats2JSON     string
		wantStatus     int
		wantState      string
		wantSchedule   string
		wantStartReq   bool
		wantHistory    string
		wantProblemErr bool
	}{
		{
			name:         "clean_zero_counters",
			stats2JSON:   `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":0,"16":0,"32":0,"64":0,"KLTSK_NEED_RBT_CNT":0,"GNRL_COMPLETED_PERCENT":0}}`,
			wantStatus:   http.StatusCreated,
			wantState:    "created_not_started",
			wantSchedule: "manual",
			wantStartReq: false,
			wantHistory:  "none_observed",
		},
		{
			name:         "succeeded_past_execution",
			stats2JSON:   `{"PxgRetVal":{"1":0,"2":0,"4":1,"8":0,"16":0,"32":0,"64":0}}`,
			wantStatus:   http.StatusCreated,
			wantState:    "created_with_past_execution",
			wantSchedule: "manual",
			wantStartReq: false,
			wantHistory:  "observed",
		},
		{
			name:         "failed_past_execution",
			stats2JSON:   `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":0,"16":1,"32":0,"64":0}}`,
			wantStatus:   http.StatusCreated,
			wantState:    "created_with_past_execution",
			wantSchedule: "manual",
			wantStartReq: false,
			wantHistory:  "observed",
		},
		{
			name:         "warning_past_execution",
			stats2JSON:   `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":1,"16":0,"32":0,"64":0}}`,
			wantStatus:   http.StatusCreated,
			wantState:    "created_with_past_execution",
			wantSchedule: "manual",
			wantStartReq: false,
			wantHistory:  "observed",
		},
		{
			name:         "unknown_history_missing_counters",
			stats2JSON:   `{"PxgRetVal":{"1":0,"2":0,"32":0,"64":0}}`,
			wantStatus:   http.StatusCreated,
			wantState:    "created_history_unknown",
			wantSchedule: "manual",
			wantStartReq: false,
			wantHistory:  "unknown",
		},
		{
			name:           "missing_active_counters_still_outcome_unknown",
			stats2JSON:     `{"PxgRetVal":{"1":0,"4":0,"8":0,"16":0,"32":0,"64":0}}`,
			wantStatus:     http.StatusBadGateway,
			wantProblemErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lab := newDeploymentRoundTripHTTP(t,
				"deployments.install.create", "tasks.deployment.get", "devices.get", "packages.deployment.get",
			)
			lab.stats2JSON.Store(tc.stats2JSON)
			body := jsonBody(t, lab.input())

			preview := workflowRequest(lab.h, http.MethodPost, "/v1/deployments/install/preview", body)
			if preview.Code != http.StatusOK {
				t.Fatalf("preview = %d: %s", preview.Code, preview.Body.String())
			}
			var previewBody struct {
				ETag      string `json:"etag"`
				CanCreate bool   `json:"can_create"`
			}
			if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil {
				t.Fatalf("decode preview: %v", err)
			}
			if previewBody.ETag == "" || !previewBody.CanCreate {
				t.Fatalf("preview did not allow installation: %s", preview.Body.String())
			}

			created := deploymentRequestWithIfMatch(lab.h, http.MethodPost, "/v1/deployments/install", body, previewBody.ETag)
			if created.Code != tc.wantStatus {
				t.Fatalf("create status = %d, want %d: %s", created.Code, tc.wantStatus, created.Body.String())
			}
			if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 1 {
				t.Fatalf("Tasks.AddTask calls = %d, want 1", got)
			}
			if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
				t.Fatalf("Tasks.RunTask calls = %d, want 0", got)
			}

			if tc.wantProblemErr {
				var problem struct {
					Code      string `json:"code"`
					Outcome   string `json:"outcome"`
					Reconcile struct {
						Method string `json:"method"`
						Href   string `json:"href"`
					} `json:"reconcile"`
				}
				if err := json.Unmarshal(created.Body.Bytes(), &problem); err != nil {
					t.Fatalf("decode problem: %v", err)
				}
				if problem.Code != "outcome_unknown" || problem.Outcome != "unknown" {
					t.Fatalf("problem code/outcome = %q/%q, want outcome_unknown/unknown: %s", problem.Code, problem.Outcome, created.Body.String())
				}
				taskRef, err := lab.client.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
				if err != nil {
					t.Fatalf("EncodeResourceRef(task): %v", err)
				}
				wantHref := "/v1/tasks/" + taskRef.String() + "/deployment"
				if problem.Reconcile.Method != http.MethodGet || problem.Reconcile.Href != wantHref {
					t.Fatalf("reconcile = %+v, want GET %s: %s", problem.Reconcile, wantHref, created.Body.String())
				}
				return
			}

			var receipt struct {
				Ref              string `json:"ref"`
				State            string `json:"state"`
				Schedule         string `json:"schedule"`
				StartRequested   *bool  `json:"start_requested"`
				ExecutionHistory string `json:"execution_history"`
			}
			if err := json.Unmarshal(created.Body.Bytes(), &receipt); err != nil {
				t.Fatalf("decode receipt: %v", err)
			}
			if receipt.Ref == "" {
				t.Fatalf("missing ref in receipt: %s", created.Body.String())
			}
			if got, want := created.Header().Get("Location"), "/v1/tasks/"+receipt.Ref+"/deployment"; got != want {
				t.Errorf("Location header = %q, want %q", got, want)
			}
			if receipt.State != tc.wantState {
				t.Errorf("state = %q, want %q: %s", receipt.State, tc.wantState, created.Body.String())
			}
			if receipt.Schedule != tc.wantSchedule {
				t.Errorf("schedule = %q, want %q: %s", receipt.Schedule, tc.wantSchedule, created.Body.String())
			}
			if receipt.StartRequested == nil || *receipt.StartRequested != tc.wantStartReq {
				t.Errorf("start_requested = %v, want %v: %s", receipt.StartRequested, tc.wantStartReq, created.Body.String())
			}
			if receipt.ExecutionHistory != tc.wantHistory {
				t.Errorf("execution_history = %q, want %q: %s", receipt.ExecutionHistory, tc.wantHistory, created.Body.String())
			}
		})
	}
}

func TestDeploymentManualInstallationRejectsStaleIfMatchWithoutWriting(t *testing.T) {
	lab := newDeploymentRoundTripHTTP(t,
		"deployments.install.create", "tasks.deployment.get", "devices.get", "packages.deployment.get",
	)
	body := jsonBody(t, lab.input())
	preview := workflowRequest(lab.h, http.MethodPost, "/v1/deployments/install/preview", body)
	if preview.Code != http.StatusOK {
		t.Fatalf("manual installation preview = %d: %s", preview.Code, preview.Body.String())
	}
	var previewBody struct {
		ETag string `json:"etag"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil || previewBody.ETag == "" {
		t.Fatalf("decode preview ETag: body=%s err=%v", preview.Body.String(), err)
	}

	lab.packageDrift.Store(true)
	stale := deploymentRequestWithIfMatch(lab.h, http.MethodPost, "/v1/deployments/install", body, previewBody.ETag)
	if stale.Code != http.StatusPreconditionFailed {
		t.Fatalf("manual installation after package drift = %d, want 412: %s", stale.Code, stale.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 0 {
		t.Fatalf("stale If-Match reached Tasks.AddTask %d times", got)
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("stale If-Match reached Tasks.RunTask %d times", got)
	}
}

func TestDeploymentRunExactTargetsHTTPCallsRunTaskOnce(t *testing.T) {
	lab := newDeploymentRoundTripHTTP(t,
		"tasks.deployment.get", "tasks.deployment.run", "devices.get", "packages.deployment.get",
	)
	taskRef, err := lab.client.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
	if err != nil {
		t.Fatalf("EncodeResourceRef(task): %v", err)
	}
	path := "/v1/tasks/" + taskRef.String() + "/deployment/run"
	body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: []adapter.DeviceRef{lab.deviceRef}})
	previewCallStart := len(lab.peer.Calls())
	preview := workflowRequest(lab.h, http.MethodPost, path+"/preview", body)
	if preview.Code != http.StatusOK {
		previewCalls := lab.peer.Calls()[previewCallStart:]
		t.Fatalf("exact-target run preview = %d after %d KSC calls (%d FindHosts, %d GetItemsChunk): %s", preview.Code, len(previewCalls), countHTTPCalls(previewCalls, "/api/v1.0/HostGroup.FindHosts"), countHTTPCalls(previewCalls, "/api/v1.0/ChunkAccessor.GetItemsChunk"), preview.Body.String())
	}
	var previewBody struct {
		ETag           string `json:"etag"`
		AssignmentMode string `json:"assignment_mode"`
		SelectedCount  int    `json:"selected_count"`
		CanRun         bool   `json:"can_run"`
		WouldBeAllowed bool   `json:"would_be_allowed"`
		BlockingReason string `json:"blocking_reason"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil {
		t.Fatalf("decode exact-target run preview: %v", err)
	}
	if previewBody.ETag == "" || previewBody.AssignmentMode != "exact_targets" || previewBody.SelectedCount != 1 || !previewBody.CanRun || !previewBody.WouldBeAllowed || previewBody.BlockingReason != "" {
		t.Fatalf("exact target was not confirmed runnable and allowed: %s", preview.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("exact-target preview called Tasks.RunTask %d times", got)
	}

	run := deploymentRequestWithIfMatch(lab.h, http.MethodPost, path, body, previewBody.ETag)
	if run.Code != http.StatusAccepted {
		t.Fatalf("exact-target run with preview If-Match = %d: %s", run.Code, run.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 1 {
		t.Fatalf("exact-target Tasks.RunTask calls = %d, want exactly one", got)
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 0 {
		t.Fatalf("exact-target run unexpectedly created %d new tasks", got)
	}
}

func TestDeploymentRunFixedTaskWithoutGroupIDRejectsStaleETagAfterGroupMove(t *testing.T) {
	lab := newDeploymentRoundTripHTTP(t,
		"tasks.deployment.get", "tasks.deployment.run", "devices.get", "packages.deployment.get",
	)
	lab.omitTaskGroupID.Store(true)
	lab.taskGroupSet.Store(true)
	lab.taskGroupID.Store(30)

	taskRef, err := lab.client.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
	if err != nil {
		t.Fatalf("EncodeResourceRef(task): %v", err)
	}
	path := "/v1/tasks/" + taskRef.String() + "/deployment/run"
	body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: []adapter.DeviceRef{lab.deviceRef}})

	preview1 := workflowRequest(lab.h, http.MethodPost, path+"/preview", body)
	if preview1.Code != http.StatusOK {
		t.Fatalf("initial exact-target preview = %d: %s", preview1.Code, preview1.Body.String())
	}
	var previewBody1 struct {
		ETag           string `json:"etag"`
		CanRun         bool   `json:"can_run"`
		WouldBeAllowed bool   `json:"would_be_allowed"`
	}
	if err := json.Unmarshal(preview1.Body.Bytes(), &previewBody1); err != nil {
		t.Fatalf("decode initial preview: %v", err)
	}
	if previewBody1.ETag == "" || !previewBody1.CanRun || !previewBody1.WouldBeAllowed {
		t.Fatalf("initial preview = %s, want non-empty etag, can_run=true, would_be_allowed=true", preview1.Body.String())
	}

	lab.taskGroupID.Store(31)

	preview2 := workflowRequest(lab.h, http.MethodPost, path+"/preview", body)
	if preview2.Code != http.StatusOK {
		t.Fatalf("fresh exact-target preview after group move = %d: %s", preview2.Code, preview2.Body.String())
	}
	var previewBody2 struct {
		ETag string `json:"etag"`
	}
	if err := json.Unmarshal(preview2.Body.Bytes(), &previewBody2); err != nil {
		t.Fatalf("decode second preview: %v", err)
	}
	if previewBody2.ETag == previewBody1.ETag {
		t.Fatalf("preview ETag did not change after authoritative task group moved 30 -> 31: etag=%s", previewBody2.ETag)
	}

	stale := deploymentRequestWithIfMatch(lab.h, http.MethodPost, path, body, previewBody1.ETag)
	if stale.Code != http.StatusPreconditionFailed {
		t.Fatalf("run with stale ETag after authoritative task group move = %d, want 412: %s", stale.Code, stale.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("stale ETag reached Tasks.RunTask %d times", got)
	}
}

func TestDeploymentRunFixedTaskWithoutGroupIDEnforcesAuthoritativeTaskGroupAuthz(t *testing.T) {
	authorize := func(_ context.Context, intent adapter.Intent) error {
		if intent.Operation == adapter.OpRunDeploymentTask && intent.ResolvedGroupID != nil && *intent.ResolvedGroupID == 31 {
			return errors.New("execute denied on task group 31")
		}
		return nil
	}
	lab := newDeploymentRoundTripHTTPWithAuthorize(t, authorize,
		"tasks.deployment.get", "tasks.deployment.run", "devices.get", "packages.deployment.get",
	)
	lab.omitTaskGroupID.Store(true)
	lab.taskGroupSet.Store(true)
	lab.taskGroupID.Store(31)

	taskRef, err := lab.client.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
	if err != nil {
		t.Fatalf("EncodeResourceRef(task): %v", err)
	}
	path := "/v1/tasks/" + taskRef.String() + "/deployment/run"
	body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: []adapter.DeviceRef{lab.deviceRef}})

	preview := workflowRequest(lab.h, http.MethodPost, path+"/preview", body)
	if preview.Code != http.StatusOK {
		t.Fatalf("preview on task group 31 = %d: %s", preview.Code, preview.Body.String())
	}
	var previewBody struct {
		ETag           string `json:"etag"`
		CanRun         bool   `json:"can_run"`
		WouldBeAllowed bool   `json:"would_be_allowed"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if previewBody.ETag == "" || !previewBody.CanRun || previewBody.WouldBeAllowed {
		t.Fatalf("preview on denied task group 31 = %s, want non-empty etag, can_run=true, would_be_allowed=false", preview.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("preview called Tasks.RunTask %d times", got)
	}

	run := deploymentRequestWithIfMatch(lab.h, http.MethodPost, path, body, previewBody.ETag)
	if run.Code != http.StatusNotFound {
		t.Fatalf("apply with fresh ETag on denied task group 31 = %d, want 404: %s", run.Code, run.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("denied task group 31 reached Tasks.RunTask %d times", got)
	}
}

func TestDeploymentRunRejectsStalePreviewWhenDeviceMovesGroups(t *testing.T) {
	lab := newDeploymentRoundTripHTTP(t,
		"tasks.deployment.get", "tasks.deployment.run", "devices.get", "packages.deployment.get",
	)
	lab.deviceGroupID.Store(0)

	taskRef, err := lab.client.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
	if err != nil {
		t.Fatalf("EncodeResourceRef(task): %v", err)
	}
	path := "/v1/tasks/" + taskRef.String() + "/deployment/run"
	body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: []adapter.DeviceRef{lab.deviceRef}})

	preview1 := workflowRequest(lab.h, http.MethodPost, path+"/preview", body)
	if preview1.Code != http.StatusOK {
		t.Fatalf("initial exact-target preview = %d: %s", preview1.Code, preview1.Body.String())
	}
	var previewBody1 struct {
		ETag           string `json:"etag"`
		CanRun         bool   `json:"can_run"`
		WouldBeAllowed bool   `json:"would_be_allowed"`
	}
	if err := json.Unmarshal(preview1.Body.Bytes(), &previewBody1); err != nil {
		t.Fatalf("decode initial preview: %v", err)
	}
	if previewBody1.ETag == "" || !previewBody1.CanRun || !previewBody1.WouldBeAllowed {
		t.Fatalf("initial preview = %s, want non-empty etag, can_run=true, would_be_allowed=true", preview1.Body.String())
	}

	// Same device instance moves from group 0 to group 30.
	lab.deviceGroupID.Store(30)

	stale := deploymentRequestWithIfMatch(lab.h, http.MethodPost, path, body, previewBody1.ETag)
	if stale.Code != http.StatusPreconditionFailed {
		t.Fatalf("apply with stale ETag after device moved 0 -> 30 = %d, want 412: %s", stale.Code, stale.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("stale ETag reached Tasks.RunTask %d times", got)
	}

	preview2 := workflowRequest(lab.h, http.MethodPost, path+"/preview", body)
	if preview2.Code != http.StatusOK {
		t.Fatalf("fresh exact-target preview after device moved 0 -> 30 = %d: %s", preview2.Code, preview2.Body.String())
	}
	var previewBody2 struct {
		ETag string `json:"etag"`
	}
	if err := json.Unmarshal(preview2.Body.Bytes(), &previewBody2); err != nil {
		t.Fatalf("decode fresh preview: %v", err)
	}
	if previewBody2.ETag == "" || previewBody2.ETag == previewBody1.ETag {
		t.Fatalf("fresh preview ETag = %q, want non-empty value distinct from %q", previewBody2.ETag, previewBody1.ETag)
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("fresh preview reached Tasks.RunTask %d times", got)
	}
}

func TestDeploymentRunRejectsDeviceGroupChangeBetweenInternalReads(t *testing.T) {
	lab := newDeploymentRoundTripHTTP(t,
		"tasks.deployment.get", "tasks.deployment.run", "devices.get", "packages.deployment.get",
	)
	lab.deviceGroupID.Store(0)

	taskRef, err := lab.client.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
	if err != nil {
		t.Fatalf("EncodeResourceRef(task): %v", err)
	}
	path := "/v1/tasks/" + taskRef.String() + "/deployment/run"
	body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: []adapter.DeviceRef{lab.deviceRef}})

	// GetItemsChunk read #1 (preview) returns group 0.
	preview := workflowRequest(lab.h, http.MethodPost, path+"/preview", body)
	if preview.Code != http.StatusOK {
		t.Fatalf("initial exact-target preview = %d: %s", preview.Code, preview.Body.String())
	}
	var previewBody struct {
		ETag           string `json:"etag"`
		CanRun         bool   `json:"can_run"`
		WouldBeAllowed bool   `json:"would_be_allowed"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil {
		t.Fatalf("decode initial preview: %v", err)
	}
	if previewBody.ETag == "" || !previewBody.CanRun || !previewBody.WouldBeAllowed {
		t.Fatalf("initial preview = %s, want non-empty etag, can_run=true, would_be_allowed=true", preview.Body.String())
	}
	if got := lab.chunkReads.Load(); got != 1 {
		t.Fatalf("preview performed %d GetItemsChunk reads, want 1", got)
	}

	// Read #2 (write pipeline Resolve -> PreviewTaskRun) still sees group 0 so If-Match matches.
	// Read #3 (MutateAny -> RunTask -> readTask) sees the same device instance in group 30.
	lab.driftDeviceGroupID.Store(30)
	lab.driftOnChunkRead.Store(3)

	apply := deploymentRequestWithIfMatch(lab.h, http.MethodPost, path, body, previewBody.ETag)
	if apply.Code != http.StatusPreconditionFailed {
		t.Fatalf("apply with group drift between internal reads = %d, want 412: %s", apply.Code, apply.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/ChunkAccessor.GetItemsChunk"); got < 3 {
		t.Fatalf("GetItemsChunk calls = %d, want >= 3 (preview, Resolve, RunTask)", got)
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("group drift between internal reads reached Tasks.RunTask %d times", got)
	}
}

func TestDeploymentRunRejectsDeviceInNewGroupWithoutExecutionRights(t *testing.T) {
	var sawReadGroup30 atomic.Bool
	var sawDeniedExecGroup30 atomic.Bool
	authorize := func(_ context.Context, intent adapter.Intent) error {
		if intent.Operation == adapter.OpGetDevice && intent.ResolvedGroupID != nil && *intent.ResolvedGroupID == 30 {
			sawReadGroup30.Store(true)
			return nil
		}
		if intent.Operation == adapter.OpRunDeploymentTask && intent.ResolvedGroupID != nil && *intent.ResolvedGroupID == 30 {
			sawDeniedExecGroup30.Store(true)
			return errors.New("execute denied on device group 30")
		}
		return nil
	}
	lab := newDeploymentRoundTripHTTPWithAuthorize(t, authorize,
		"tasks.deployment.get", "tasks.deployment.run", "devices.get", "packages.deployment.get",
	)
	lab.deviceGroupID.Store(0)

	taskRef, err := lab.client.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
	if err != nil {
		t.Fatalf("EncodeResourceRef(task): %v", err)
	}
	path := "/v1/tasks/" + taskRef.String() + "/deployment/run"
	body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: []adapter.DeviceRef{lab.deviceRef}})

	preview1 := workflowRequest(lab.h, http.MethodPost, path+"/preview", body)
	if preview1.Code != http.StatusOK {
		t.Fatalf("initial preview in group 0 = %d: %s", preview1.Code, preview1.Body.String())
	}
	var previewBody1 struct {
		ETag           string `json:"etag"`
		CanRun         bool   `json:"can_run"`
		WouldBeAllowed bool   `json:"would_be_allowed"`
	}
	if err := json.Unmarshal(preview1.Body.Bytes(), &previewBody1); err != nil {
		t.Fatalf("decode initial preview: %v", err)
	}
	if previewBody1.ETag == "" || !previewBody1.CanRun || !previewBody1.WouldBeAllowed {
		t.Fatalf("initial preview = %s, want non-empty etag, can_run=true, would_be_allowed=true", preview1.Body.String())
	}

	// Move the same device instance to group 30 (readable, execute denied).
	lab.deviceGroupID.Store(30)

	preview2 := workflowRequest(lab.h, http.MethodPost, path+"/preview", body)
	if preview2.Code != http.StatusOK {
		t.Fatalf("fresh preview in group 30 = %d: %s", preview2.Code, preview2.Body.String())
	}
	var previewBody2 struct {
		ETag           string `json:"etag"`
		CanRun         bool   `json:"can_run"`
		WouldBeAllowed bool   `json:"would_be_allowed"`
	}
	if err := json.Unmarshal(preview2.Body.Bytes(), &previewBody2); err != nil {
		t.Fatalf("decode fresh preview: %v", err)
	}
	if previewBody2.ETag == "" || previewBody2.ETag == previewBody1.ETag || !previewBody2.CanRun || previewBody2.WouldBeAllowed {
		t.Fatalf("fresh preview in denied group 30 = %s, want distinct non-empty etag, can_run=true, would_be_allowed=false", preview2.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("fresh preview reached Tasks.RunTask %d times", got)
	}

	stale := deploymentRequestWithIfMatch(lab.h, http.MethodPost, path, body, previewBody1.ETag)
	if stale.Code != http.StatusPreconditionFailed {
		t.Fatalf("apply with stale ETag1 after move to group 30 = %d, want 412: %s", stale.Code, stale.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("stale ETag1 reached Tasks.RunTask %d times", got)
	}

	denied := deploymentRequestWithIfMatch(lab.h, http.MethodPost, path, body, previewBody2.ETag)
	if denied.Code != http.StatusNotFound {
		t.Fatalf("apply with fresh ETag2 in denied group 30 = %d, want 404: %s", denied.Code, denied.Body.String())
	}
	if got := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
		t.Fatalf("denied group 30 reached Tasks.RunTask %d times", got)
	}
	if !sawReadGroup30.Load() {
		t.Fatal("expected OpGetDevice authorization check for group 30")
	}
	if !sawDeniedExecGroup30.Load() {
		t.Fatal("expected OpRunDeploymentTask authorization denial for group 30")
	}
}

func TestDeploymentManualInstallationFailsBeforeAddTaskOnKnownBudgetShortfall(t *testing.T) {
	type hostSpec struct {
		host     string
		instance string
	}
	makeHosts := func(n int) []hostSpec {
		hosts := make([]hostSpec, 0, n)
		for i := 1; i <= n; i++ {
			hosts = append(hosts, hostSpec{
				host:     fmt.Sprintf("confirmed-linux-%02d", i),
				instance: fmt.Sprintf("agent-installation-%02d", i),
			})
		}
		return hosts
	}
	newPagedLab := func(t *testing.T, hosts []hostSpec) (
		h *Handler,
		client *adapter.Client,
		peer *kscapitest.Peer,
		pkgRef adapter.ResourceRef,
		targetRefs []adapter.DeviceRef,
		onePerChunk *atomic.Bool,
		failGetTaskData *atomic.Bool,
	) {
		t.Helper()
		onePerChunk = &atomic.Bool{}
		onePerChunk.Store(true)
		failGetTaskData = &atomic.Bool{}

		rows := make([]map[string]any, 0, len(hosts))
		hostList := make([]map[string]any, 0, len(hosts))
		for _, hs := range hosts {
			rows = append(rows, map[string]any{
				"KLHST_WKS_HOSTNAME": hs.host,
				"KLHST_INSTANCEID":   hs.instance,
				"KLVSRV_ID":          0,
				"KLHST_WKS_GROUPID":  0,
				"KLHST_WKS_DN":       "Linux endpoint",
				"KLHST_WKS_OS_NAME":  "Linux",
				"KLHST_WKS_PTYPE":    6,
				"KLHST_WKS_STATUS":   4,
			})
			hostList = append(hostList, map[string]any{
				"type": "params",
				"value": map[string]any{
					"HostName":    hs.host,
					"Preliminary": false,
				},
			})
		}
		taskDataBytes, err := json.Marshal(map[string]any{
			"PxgRetVal": map[string]any{
				"TASKSCH_TYPE": 0,
				"TASK_INFO_PARAMS": map[string]any{
					"DisplayName":                     deploymentTestName,
					"PRTS_TASK_GROUPID":               -1,
					"PRTS_TASK_TARGET_COMPUTERS_TYPE": 1,
					"klprts-TaskScheduleSubtype":      256,
					"HostList":                        hostList,
				},
				"TASK_ADDITIONAL_PARAMS": map[string]any{
					"KLTSKDPL_PACKAGE_PRODUCT":              19,
					"KLTSK_RI_CHECK_OS":                     true,
					"KLTSK_RI_USE_NAGENT":                   true,
					"KLTSK_RI_USE_SHARE":                    false,
					"KLTSK_RI_USE_SHARE_SRV":                false,
					"KLTSK_RI_USE_SHARE_UA":                 false,
					"KLTSK_RU_REBOOT_IMMEDIATELY":           false,
					"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":        false,
					"KLTSK_RU_FORCE_APPS_CLOSED":            false,
					"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD": 0,
					"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":   0,
				},
			},
		})
		if err != nil {
			t.Fatalf("marshal task data: %v", err)
		}

		override := func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
			switch call.Method {
			case "/api/v1.0/PackagesApi.GetPackageInfo2":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLPKG_NPI_NAME":"linux-endpoint","KLPKG_NPI_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","KLPKG_NPI_PRODUCT_VERSION":"12.2","KLPKG_NPI_EXTRA_DATA":{"KLPKG_PLATFORM":6,"KLPKG_TYPE":1,"KLPKG_PRD_TYPE":2,"KLPKG_FORMAT":1}}}}`)
			case "/api/v1.0/HostGroup.FindHosts":
				writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"strAccessor":"acc-paged"}`, len(rows)))
			case "/api/v1.0/ChunkAccessor.GetItemsChunk":
				var req struct {
					Start int `json:"nStart"`
					Count int `json:"nCount"`
				}
				if decErr := json.Unmarshal(call.Body, &req); decErr != nil {
					t.Errorf("decode GetItemsChunk: %v", decErr)
					return true
				}
				if req.Start >= len(rows) {
					kscapitest.WriteChunk(t, w, nil)
					return true
				}
				end := len(rows)
				if onePerChunk.Load() {
					end = req.Start + 1
				} else if req.Start+req.Count < end {
					end = req.Start + req.Count
				}
				kscapitest.WriteChunk(t, w, rows[req.Start:end])
			case "/api/v1.0/ChunkAccessor.Release":
				writeHTTPResponse(t, w, `{}`)
			case "/api/v1.0/Tasks.AddTask":
				writeHTTPResponse(t, w, `{"PxgRetVal":"`+deploymentTestTaskID+`"}`)
			case "/api/v1.0/Tasks.GetTaskGroup":
				writeHTTPResponse(t, w, `{"PxgRetVal":-1}`)
			case "/api/v1.0/Tasks.GetTask":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"TASK_UNIQUE_ID":"`+deploymentTestTaskID+`","TASK_NAME":"Remote Installation","DisplayName":"`+deploymentTestName+`","TASKID_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","TASKID_VERSION":"12.2"}}`)
			case "/api/v1.0/Tasks.GetTaskData":
				if failGetTaskData.Load() {
					w.WriteHeader(http.StatusServiceUnavailable)
					return true
				}
				writeHTTPResponse(t, w, string(taskDataBytes))
			case "/api/v1.0/Tasks.GetTaskStartEvent":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"EVENT_TYPE":"PRTS_EVENT_NONE"}}`)
			case "/api/v1.0/Tasks.GetTaskStatistics2":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":0,"16":0,"32":0,"64":0,"KLTSK_NEED_RBT_CNT":0,"GNRL_COMPLETED_PERCENT":0}}`)
			case "/api/v1.0/Tasks.RunTask":
				writeHTTPResponse(t, w, `{}`)
			default:
				return false
			}
			return true
		}

		var key adapter.ReferenceKey
		h, client, peer, key = administrationPeer(t, override,
			"deployments.install.create", "tasks.deployment.get", "devices.get", "packages.deployment.get",
		)
		pkgRef, err = client.EncodeIntResourceRef(adapter.RefKindPackage, 19)
		if err != nil {
			t.Fatalf("EncodeIntResourceRef(package): %v", err)
		}
		// Warm the KSC session before measuring the per-request RPC boundary:
		// 4 hosts at 1 row/chunk uses 8 warm ordinary RPCs (15-8 = 7 remaining == manualInstallationCommitAndVerifyRPCs),
		// while a cold StartSession consumes 1 extra ordinary RPC.
		if _, warmErr := client.Deployments().Package(t.Context(), pkgRef); warmErr != nil {
			t.Fatalf("warm session via Package: %v", warmErr)
		}
		targetRefs = make([]adapter.DeviceRef, 0, len(hosts))
		for _, hs := range hosts {
			targetRefs = append(targetRefs, makeSignedTestDeviceRef(t, key, workflowScope, hs.host, hs.instance))
		}
		return h, client, peer, pkgRef, targetRefs, onePerChunk, failGetTaskData
	}

	t.Run("four_hosts_one_per_chunk_succeeds", func(t *testing.T) {
		h, _, peer, pkgRef, targetRefs, _, _ := newPagedLab(t, makeHosts(4))
		body := jsonBody(t, adapter.ManualInstallationInput{
			PackageRef: pkgRef,
			Name:       deploymentTestName,
			TargetRefs: targetRefs,
		})

		preview := workflowRequest(h, http.MethodPost, "/v1/deployments/install/preview", body)
		if preview.Code != http.StatusOK {
			t.Fatalf("preview = %d: %s", preview.Code, preview.Body.String())
		}
		var previewBody struct {
			ETag           string `json:"etag"`
			CanCreate      bool   `json:"can_create"`
			WouldBeAllowed bool   `json:"would_be_allowed"`
			BlockingReason string `json:"blocking_reason"`
		}
		if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil {
			t.Fatalf("decode preview: %v", err)
		}
		if previewBody.ETag == "" || !previewBody.CanCreate || !previewBody.WouldBeAllowed || previewBody.BlockingReason != "" {
			t.Fatalf("preview = %s, want etag, can_create=true, would_be_allowed=true, blocking_reason=\"\"", preview.Body.String())
		}

		created := deploymentRequestWithIfMatch(h, http.MethodPost, "/v1/deployments/install", body, previewBody.ETag)
		if created.Code != http.StatusCreated {
			t.Fatalf("create = %d, want 201: %s", created.Code, created.Body.String())
		}
		if got := countHTTPCalls(peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 1 {
			t.Fatalf("Tasks.AddTask calls = %d, want 1", got)
		}
		if got := countHTTPCalls(peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
			t.Fatalf("Tasks.RunTask calls = %d, want 0", got)
		}
	})

	t.Run("five_hosts_one_per_chunk_fails_before_add_task", func(t *testing.T) {
		h, _, peer, pkgRef, targetRefs, onePerChunk, _ := newPagedLab(t, makeHosts(5))
		body := jsonBody(t, adapter.ManualInstallationInput{
			PackageRef: pkgRef,
			Name:       deploymentTestName,
			TargetRefs: targetRefs,
		})

		preview := workflowRequest(h, http.MethodPost, "/v1/deployments/install/preview", body)
		if preview.Code != http.StatusOK {
			t.Fatalf("preview = %d: %s", preview.Code, preview.Body.String())
		}
		var previewBody struct {
			ETag           string `json:"etag"`
			CanCreate      bool   `json:"can_create"`
			WouldBeAllowed bool   `json:"would_be_allowed"`
			BlockingReason string `json:"blocking_reason"`
		}
		if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil {
			t.Fatalf("decode preview: %v", err)
		}
		if previewBody.ETag == "" || previewBody.CanCreate || previewBody.WouldBeAllowed || previewBody.BlockingReason != "insufficient_rpc_budget" {
			t.Errorf("preview = %s, want can_create=false, would_be_allowed=false, blocking_reason=insufficient_rpc_budget", preview.Body.String())
		}
		if got := countHTTPCalls(peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 0 {
			t.Fatalf("preview called Tasks.AddTask %d times, want 0", got)
		}

		checkCreateRejected := func(t *testing.T, label, etag string) {
			t.Helper()
			callStart := len(peer.Calls())
			created := deploymentRequestWithIfMatch(h, http.MethodPost, "/v1/deployments/install", body, etag)
			calls := peer.Calls()[callStart:]
			if created.Code != http.StatusTooManyRequests {
				t.Fatalf("%s create = %d, want 429 (AddTask=%d, RunTask=%d): %s",
					label, created.Code,
					countHTTPCalls(calls, "/api/v1.0/Tasks.AddTask"),
					countHTTPCalls(calls, "/api/v1.0/Tasks.RunTask"),
					created.Body.String(),
				)
			}
			var problem struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(created.Body.Bytes(), &problem); err != nil {
				t.Fatalf("%s decode problem: %v", label, err)
			}
			if problem.Code != "budget_exceeded" {
				t.Fatalf("%s problem code = %q, want budget_exceeded: %s", label, problem.Code, created.Body.String())
			}
			if created.Header().Get("Retry-After") == "" {
				t.Fatalf("%s missing Retry-After header", label)
			}
			if got := countHTTPCalls(calls, "/api/v1.0/Tasks.AddTask"); got != 0 {
				t.Fatalf("%s Tasks.AddTask calls = %d, want 0", label, got)
			}
			if got := countHTTPCalls(calls, "/api/v1.0/Tasks.RunTask"); got != 0 {
				t.Fatalf("%s Tasks.RunTask calls = %d, want 0", label, got)
			}
		}

		// Case 1: create with ETag from the one-per-chunk preview.
		checkCreateRejected(t, "blocked_preview_etag", previewBody.ETag)

		// Case 2: preview returns all 5 hosts in 1 chunk (allowed), then create returns 1 host per chunk.
		onePerChunk.Store(false)
		allowedPreview := workflowRequest(h, http.MethodPost, "/v1/deployments/install/preview", body)
		if allowedPreview.Code != http.StatusOK {
			t.Fatalf("single-chunk preview = %d: %s", allowedPreview.Code, allowedPreview.Body.String())
		}
		var allowedBody struct {
			ETag      string `json:"etag"`
			CanCreate bool   `json:"can_create"`
		}
		if err := json.Unmarshal(allowedPreview.Body.Bytes(), &allowedBody); err != nil {
			t.Fatalf("decode single-chunk preview: %v", err)
		}
		if allowedBody.ETag == "" || !allowedBody.CanCreate {
			t.Fatalf("single-chunk preview = %s, want non-empty etag and can_create=true", allowedPreview.Body.String())
		}
		onePerChunk.Store(true)
		checkCreateRejected(t, "paging_drift_after_allowed_preview", allowedBody.ETag)
	})

	t.Run("uncertain_post_add_task_failure_retains_reconcile_link", func(t *testing.T) {
		h, client, peer, pkgRef, targetRefs, _, failGetTaskData := newPagedLab(t, makeHosts(1))
		body := jsonBody(t, adapter.ManualInstallationInput{
			PackageRef: pkgRef,
			Name:       deploymentTestName,
			TargetRefs: targetRefs,
		})

		preview := workflowRequest(h, http.MethodPost, "/v1/deployments/install/preview", body)
		if preview.Code != http.StatusOK {
			t.Fatalf("preview = %d: %s", preview.Code, preview.Body.String())
		}
		var previewBody struct {
			ETag      string `json:"etag"`
			CanCreate bool   `json:"can_create"`
		}
		if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil {
			t.Fatalf("decode preview: %v", err)
		}
		if previewBody.ETag == "" || !previewBody.CanCreate {
			t.Fatalf("preview = %s, want non-empty etag and can_create=true", preview.Body.String())
		}

		failGetTaskData.Store(true)
		created := deploymentRequestWithIfMatch(h, http.MethodPost, "/v1/deployments/install", body, previewBody.ETag)
		if created.Code != http.StatusBadGateway {
			t.Fatalf("create = %d, want 502: %s", created.Code, created.Body.String())
		}
		var problem struct {
			Code      string `json:"code"`
			Outcome   string `json:"outcome"`
			Reconcile struct {
				Method string `json:"method"`
				Href   string `json:"href"`
			} `json:"reconcile"`
		}
		if err := json.Unmarshal(created.Body.Bytes(), &problem); err != nil {
			t.Fatalf("decode problem: %v", err)
		}
		if problem.Code != "outcome_unknown" || problem.Outcome != "unknown" {
			t.Fatalf("problem code/outcome = %q/%q, want outcome_unknown/unknown: %s", problem.Code, problem.Outcome, created.Body.String())
		}
		taskRef, err := client.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
		if err != nil {
			t.Fatalf("EncodeResourceRef(task): %v", err)
		}
		wantHref := "/v1/tasks/" + taskRef.String() + "/deployment"
		if problem.Reconcile.Method != http.MethodGet || problem.Reconcile.Href != wantHref {
			t.Fatalf("reconcile = %+v, want GET %s: %s", problem.Reconcile, wantHref, created.Body.String())
		}
		if got := countHTTPCalls(peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 1 {
			t.Fatalf("Tasks.AddTask calls = %d, want 1", got)
		}
		if got := countHTTPCalls(peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
			t.Fatalf("Tasks.RunTask calls = %d, want 0", got)
		}
	})
}

func extractRequestedHosts(filter string) []string {
	const prefix = `(KLHST_WKS_HOSTNAME = "`
	var out []string
	rest := filter
	for {
		idx := strings.Index(rest, prefix)
		if idx < 0 {
			return out
		}
		rest = rest[idx+len(prefix):]
		end := strings.IndexByte(rest, '"')
		if end < 0 {
			return out
		}
		out = append(out, rest[:end])
		rest = rest[end+1:]
	}
}

func TestDeploymentRunPreviewExactTargetChunkedCoverage(t *testing.T) {

	type previewResponse struct {
		Task struct {
			Assignment struct {
				Kind             string            `json:"kind"`
				Coverage         string            `json:"coverage"`
				IdentityVerified bool              `json:"identity_verified"`
				ConfiguredCount  *int              `json:"configured_count"`
				VerifiedCount    *int              `json:"verified_count"`
				TargetsTruncated bool              `json:"targets_truncated"`
				Targets          []json.RawMessage `json:"targets"`
			} `json:"assignment"`
		} `json:"task"`
		AssignmentMode  string `json:"assignment_mode"`
		SelectedCount   int    `json:"selected_count"`
		AdditionalCount *int   `json:"additional_count"`
		MissingCount    *int   `json:"missing_count"`
		CanRun          bool   `json:"can_run"`
		BlockingReason  string `json:"blocking_reason"`
	}

	newLab := func(t *testing.T, assignedCount int, limits adapter.Limits) (*Handler, *adapter.Client, *kscapitest.Peer, adapter.ResourceRef, []adapter.DeviceRef) {
		t.Helper()

		type hostSpec struct {
			host     string
			instance string
		}
		hosts := make([]hostSpec, 0, assignedCount)
		hostList := make([]map[string]any, 0, assignedCount)
		byName := make(map[string]map[string]any, assignedCount)
		for i := range assignedCount {
			hs := hostSpec{
				host:     fmt.Sprintf("chunked-host-%03d", i),
				instance: fmt.Sprintf("chunked-inst-%03d", i),
			}
			hosts = append(hosts, hs)
			hostList = append(hostList, map[string]any{
				"type": "params",
				"value": map[string]any{
					"HostName":    hs.host,
					"Preliminary": false,
				},
			})
			byName[hs.host] = map[string]any{
				"KLHST_WKS_HOSTNAME": hs.host,
				"KLHST_INSTANCEID":   hs.instance,
				"KLVSRV_ID":          0,
				"KLHST_WKS_GROUPID":  1,
				"KLHST_WKS_DN":       "Linux endpoint " + hs.host,
				"KLHST_WKS_OS_NAME":  "Linux",
				"KLHST_WKS_PTYPE":    6,
				"KLHST_WKS_STATUS":   4,
			}
		}
		taskDataBytes, err := json.Marshal(map[string]any{
			"PxgRetVal": map[string]any{
				"TASKSCH_TYPE": 0,
				"TASK_INFO_PARAMS": map[string]any{
					"DisplayName":                     deploymentTestName,
					"PRTS_TASK_GROUPID":               -1,
					"PRTS_TASK_TARGET_COMPUTERS_TYPE": 1,
					"klprts-TaskScheduleSubtype":      256,
					"HostList":                        hostList,
				},
				"TASK_ADDITIONAL_PARAMS": map[string]any{
					"KLTSKDPL_PACKAGE_PRODUCT":              19,
					"KLTSK_RI_CHECK_OS":                     true,
					"KLTSK_RI_USE_NAGENT":                   true,
					"KLTSK_RI_USE_SHARE":                    false,
					"KLTSK_RI_USE_SHARE_SRV":                false,
					"KLTSK_RI_USE_SHARE_UA":                 false,
					"KLTSK_RU_REBOOT_IMMEDIATELY":           false,
					"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":        false,
					"KLTSK_RU_FORCE_APPS_CLOSED":            false,
					"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD": 0,
					"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":   0,
				},
			},
		})
		if err != nil {
			t.Fatalf("marshal task data: %v", err)
		}

		var (
			mu        sync.Mutex
			accSeq    int
			accessors = make(map[string][]map[string]any)
		)
		peer := kscapitest.NewPeer(t)
		peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
			switch call.Method {
			case "/api/v1.0/Session.StartSession":
				kscapitest.WriteSession(t, w, "test-workflow")
			case "/api/v1.0/Session.EndSession", "/api/v1.0/ChunkAccessor.Release":
				writeHTTPResponse(t, w, `{}`)
			case "/api/v1.0/HostGroup.GroupIdGroups":
				writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
			case "/api/v1.0/HostGroup.GroupIdUnassigned":
				writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
			case "/api/v1.0/HostGroup.GetGroupInfoEx":
				var in struct {
					ID int `json:"nGroupId"`
				}
				if decErr := json.Unmarshal(call.Body, &in); decErr != nil {
					t.Error(decErr)
				}
				writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"id":%d,"parentId":-1,"name":"Group %d","KLGRP_CHLDGRP_CNT":0,"KLGRP_CHLDHST_CNT":0}}`, in.ID, in.ID))
			case "/api/v1.0/PackagesApi.GetPackageInfo2":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLPKG_NPI_NAME":"linux-endpoint","KLPKG_NPI_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","KLPKG_NPI_PRODUCT_VERSION":"12.2","KLPKG_NPI_EXTRA_DATA":{"KLPKG_PLATFORM":6,"KLPKG_TYPE":1,"KLPKG_PRD_TYPE":2,"KLPKG_FORMAT":1}}}}`)
			case "/api/v1.0/HostGroup.FindHosts":
				var in struct {
					Filter string `json:"wstrFilter"`
				}
				if decErr := json.Unmarshal(call.Body, &in); decErr != nil {
					t.Errorf("decode FindHosts: %v", decErr)
					return
				}
				names := extractRequestedHosts(in.Filter)
				rows := make([]map[string]any, 0, len(names))
				for _, name := range names {
					row, ok := byName[name]
					if !ok {
						t.Errorf("FindHosts requested unknown host %q", name)
						continue
					}
					rows = append(rows, row)
				}
				mu.Lock()
				accSeq++
				accID := fmt.Sprintf("acc-chunk-%d", accSeq)
				accessors[accID] = rows
				mu.Unlock()
				writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"strAccessor":%q}`, len(rows), accID))
			case "/api/v1.0/ChunkAccessor.GetItemsChunk":
				var in struct {
					Accessor string `json:"strAccessor"`
					Start    int    `json:"nStart"`
					Count    int    `json:"nCount"`
				}
				if decErr := json.Unmarshal(call.Body, &in); decErr != nil {
					t.Errorf("decode GetItemsChunk: %v", decErr)
					return
				}
				mu.Lock()
				rows := accessors[in.Accessor]
				mu.Unlock()
				if in.Start >= len(rows) {
					kscapitest.WriteChunk(t, w, nil)
					return
				}
				end := min(in.Start+in.Count, len(rows))
				kscapitest.WriteChunk(t, w, rows[in.Start:end])
			case "/api/v1.0/Tasks.GetTaskGroup":
				writeHTTPResponse(t, w, `{"PxgRetVal":-1}`)
			case "/api/v1.0/Tasks.GetTask":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"TASK_UNIQUE_ID":"`+deploymentTestTaskID+`","TASK_NAME":"Remote Installation","DisplayName":"`+deploymentTestName+`","TASKID_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","TASKID_VERSION":"12.2"}}`)
			case "/api/v1.0/Tasks.GetTaskData":
				writeHTTPResponse(t, w, string(taskDataBytes))
			case "/api/v1.0/Tasks.GetTaskStartEvent":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"EVENT_TYPE":"PRTS_EVENT_NONE"}}`)
			case "/api/v1.0/Tasks.GetTaskStatistics2":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":0,"16":0,"32":0,"64":0,"KLTSK_NEED_RBT_CNT":0,"GNRL_COMPLETED_PERCENT":0}}`)
			case "/api/v1.0/Tasks.RunTask":
				writeHTTPResponse(t, w, `{}`)
			default:
				http.NotFound(w, r)
			}
		})

		key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
		if err != nil {
			t.Fatal(err)
		}
		ops := []string{"tasks.deployment.get", "tasks.deployment.run", "devices.get", "packages.deployment.get"}
		policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
			TargetGeneration:  workflowScope,
			AllowOperations:   ops,
			RequireIfMatchFor: []adapter.Impact{adapter.ImpactUpdate, adapter.ImpactDestructive},
		})
		if err != nil {
			t.Fatal(err)
		}
		client, err := adapter.NewClient(adapter.Config{
			Endpoint:         peer.Endpoint(),
			TargetGeneration: workflowScope,
			ReferenceKey:     key,
			RootCAs:          peer.CertPool(),
			Limits:           limits,
			Credentials: func(context.Context) (adapter.Credentials, error) {
				return adapter.PasswordCredentials("http-test-user", passwordCanary), nil
			},
			Authorize: policy.Authorize,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { closeHTTPTestClient(t, client) })
		h, err := NewHandler(HandlerConfig{
			Client:      client,
			BearerToken: bearerCanary,
			MaxInFlight: 4,
			MaxQueue:    4,
			Policy:      policy,
			Logger:      slog.New(slog.DiscardHandler),
		})
		if err != nil {
			t.Fatal(err)
		}
		pkgRef, err := client.EncodeIntResourceRef(adapter.RefKindPackage, 19)
		if err != nil {
			t.Fatalf("EncodeIntResourceRef(package): %v", err)
		}
		if _, err := client.Deployments().Package(t.Context(), pkgRef); err != nil {
			t.Fatalf("warm session via Package: %v", err)
		}
		taskRef, err := client.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
		if err != nil {
			t.Fatalf("EncodeResourceRef(task): %v", err)
		}
		selected := make([]adapter.DeviceRef, 0, 24)
		for _, hs := range hosts[:24] {
			selected = append(selected, makeSignedTestDeviceRef(t, key, workflowScope, hs.host, hs.instance))
		}
		return h, client, peer, taskRef, selected
	}

	t.Run("100_assigned_default_budget", func(t *testing.T) {
		h, _, peer, taskRef, selected := newLab(t, 100, adapter.Limits{})
		callStart := len(peer.Calls())
		body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: selected})
		rec := workflowRequest(h, http.MethodPost, "/v1/tasks/"+taskRef.String()+"/deployment/run/preview", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("preview = %d: %s", rec.Code, rec.Body.String())
		}
		var got previewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode preview: %v", err)
		}
		if got.CanRun || got.BlockingReason != "fixed_assignment_does_not_match_selected_targets" {
			t.Fatalf("can_run=%v blocking_reason=%q, want false/fixed_assignment_does_not_match_selected_targets: %s", got.CanRun, got.BlockingReason, rec.Body.String())
		}
		if got.AdditionalCount == nil || *got.AdditionalCount != 76 || got.MissingCount == nil || *got.MissingCount != 0 {
			t.Fatalf("additional=%v missing=%v, want 76/0: %s", got.AdditionalCount, got.MissingCount, rec.Body.String())
		}
		if calls := countHTTPCalls(peer.Calls()[callStart:], "/api/v1.0/HostGroup.FindHosts"); calls != 1 {
			t.Fatalf("FindHosts calls = %d, want 1", calls)
		}
	})

	t.Run("101_assigned_default_budget", func(t *testing.T) {
		h, _, peer, taskRef, selected := newLab(t, 101, adapter.Limits{})
		callStart := len(peer.Calls())
		body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: selected})
		rec := workflowRequest(h, http.MethodPost, "/v1/tasks/"+taskRef.String()+"/deployment/run/preview", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("preview = %d: %s", rec.Code, rec.Body.String())
		}
		var got previewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode preview: %v", err)
		}
		if got.CanRun || got.BlockingReason != "fixed_assignment_does_not_match_selected_targets" {
			t.Fatalf("can_run=%v blocking_reason=%q, want false/fixed_assignment_does_not_match_selected_targets: %s", got.CanRun, got.BlockingReason, rec.Body.String())
		}
		if got.AdditionalCount == nil || *got.AdditionalCount != 77 || got.MissingCount == nil || *got.MissingCount != 0 {
			t.Fatalf("additional=%v missing=%v, want 77/0: %s", got.AdditionalCount, got.MissingCount, rec.Body.String())
		}
		if !got.Task.Assignment.TargetsTruncated || len(got.Task.Assignment.Targets) != 100 {
			t.Fatalf("targets_truncated=%v len(targets)=%d, want true/100", got.Task.Assignment.TargetsTruncated, len(got.Task.Assignment.Targets))
		}
		if got.Task.Assignment.VerifiedCount == nil || *got.Task.Assignment.VerifiedCount != 101 || got.Task.Assignment.ConfiguredCount == nil || *got.Task.Assignment.ConfiguredCount != 101 {
			t.Fatalf("verified=%v configured=%v, want 101/101", got.Task.Assignment.VerifiedCount, got.Task.Assignment.ConfiguredCount)
		}
		if calls := countHTTPCalls(peer.Calls()[callStart:], "/api/v1.0/HostGroup.FindHosts"); calls != 2 {
			t.Fatalf("FindHosts calls = %d, want 2", calls)
		}
	})

	t.Run("500_assigned_default_budget_fails_closed_unknown_counts", func(t *testing.T) {
		h, _, peer, taskRef, selected := newLab(t, 500, adapter.Limits{})
		callStart := len(peer.Calls())
		body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: selected})
		rec := workflowRequest(h, http.MethodPost, "/v1/tasks/"+taskRef.String()+"/deployment/run/preview", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("preview = %d: %s", rec.Code, rec.Body.String())
		}
		var got previewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode preview: %v", err)
		}
		if got.CanRun || got.BlockingReason != "assignment_not_verifiable" {
			t.Fatalf("can_run=%v blocking_reason=%q, want false/assignment_not_verifiable: %s", got.CanRun, got.BlockingReason, rec.Body.String())
		}
		if got.AdditionalCount != nil || got.MissingCount != nil {
			t.Fatalf("additional=%v missing=%v, want nil/nil: %s", got.AdditionalCount, got.MissingCount, rec.Body.String())
		}
		if got.Task.Assignment.VerifiedCount != nil || got.Task.Assignment.ConfiguredCount == nil || *got.Task.Assignment.ConfiguredCount != 500 {
			t.Fatalf("verified=%v configured=%v, want nil/500", got.Task.Assignment.VerifiedCount, got.Task.Assignment.ConfiguredCount)
		}
		if calls := countHTTPCalls(peer.Calls()[callStart:], "/api/v1.0/Tasks.RunTask"); calls != 0 {
			t.Fatalf("Tasks.RunTask calls = %d, want 0", calls)
		}
		if calls := countHTTPCalls(peer.Calls()[callStart:], "/api/v1.0/HostGroup.FindHosts"); calls != 0 {
			t.Fatalf("FindHosts calls = %d, want 0 (should fail closed before chunk reads)", calls)
		}
	})

	t.Run("500_assigned_larger_budget_compares_all_chunks", func(t *testing.T) {
		h, _, peer, taskRef, selected := newLab(t, 500, adapter.Limits{MaxRPCs: 32})
		callStart := len(peer.Calls())
		body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "exact_targets", TargetRefs: selected})
		rec := workflowRequest(h, http.MethodPost, "/v1/tasks/"+taskRef.String()+"/deployment/run/preview", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("preview = %d: %s", rec.Code, rec.Body.String())
		}
		var got previewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode preview: %v", err)
		}
		if got.CanRun || got.BlockingReason != "fixed_assignment_does_not_match_selected_targets" {
			t.Fatalf("can_run=%v blocking_reason=%q, want false/fixed_assignment_does_not_match_selected_targets: %s", got.CanRun, got.BlockingReason, rec.Body.String())
		}
		if got.AdditionalCount == nil || *got.AdditionalCount != 476 || got.MissingCount == nil || *got.MissingCount != 0 {
			t.Fatalf("additional=%v missing=%v, want 476/0: %s", got.AdditionalCount, got.MissingCount, rec.Body.String())
		}
		if !got.Task.Assignment.TargetsTruncated || len(got.Task.Assignment.Targets) != 100 {
			t.Fatalf("targets_truncated=%v len(targets)=%d, want true/100", got.Task.Assignment.TargetsTruncated, len(got.Task.Assignment.Targets))
		}
		if got.Task.Assignment.VerifiedCount == nil || *got.Task.Assignment.VerifiedCount != 500 || got.Task.Assignment.ConfiguredCount == nil || *got.Task.Assignment.ConfiguredCount != 500 {
			t.Fatalf("verified=%v configured=%v, want 500/500", got.Task.Assignment.VerifiedCount, got.Task.Assignment.ConfiguredCount)
		}
		if calls := countHTTPCalls(peer.Calls()[callStart:], "/api/v1.0/HostGroup.FindHosts"); calls != 5 {
			t.Fatalf("FindHosts calls = %d, want 5", calls)
		}
	})
}

func TestDeploymentResolveBudgetExceededReturnsRetryAfter(t *testing.T) {
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "resolve-budget-session")
		case "/api/v1.0/Session.EndSession":
			writeHTTPResponse(t, w, `{}`)
		case "/api/v1.0/PackagesApi.GetPackageInfo2":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLPKG_NPI_NAME":"linux-endpoint","KLPKG_NPI_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","KLPKG_NPI_PRODUCT_VERSION":"12.2","KLPKG_NPI_EXTRA_DATA":{"KLPKG_PLATFORM":6,"KLPKG_TYPE":1,"KLPKG_PRD_TYPE":2,"KLPKG_FORMAT":1}}}}`)
		default:
			http.NotFound(w, r)
		}
	})
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	ops := []string{"deployments.install.create", "tasks.deployment.get", "devices.get", "packages.deployment.get"}
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration:  workflowScope,
		AllowOperations:   ops,
		RequireIfMatchFor: []adapter.Impact{adapter.ImpactUpdate, adapter.ImpactDestructive},
	})
	if err != nil {
		t.Fatal(err)
	}
	client, err := adapter.NewClient(adapter.Config{
		Endpoint:         peer.Endpoint(),
		TargetGeneration: workflowScope,
		ReferenceKey:     key,
		RootCAs:          peer.CertPool(),
		Limits:           adapter.Limits{MaxRPCs: 2},
		Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("http-test-user", passwordCanary), nil
		},
		Authorize: policy.Authorize,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeHTTPTestClient(t, client) })
	h, err := NewHandler(HandlerConfig{
		Client:      client,
		BearerToken: bearerCanary,
		MaxInFlight: 4,
		MaxQueue:    4,
		Policy:      policy,
		Logger:      slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	pkgRef, err := client.EncodeIntResourceRef(adapter.RefKindPackage, 19)
	if err != nil {
		t.Fatal(err)
	}
	devRef := makeSignedTestDeviceRef(t, key, workflowScope, deploymentTestHost, deploymentTestInstance)
	body := jsonBody(t, adapter.ManualInstallationInput{
		PackageRef: pkgRef,
		Name:       deploymentTestName,
		TargetRefs: []adapter.DeviceRef{devRef},
	})
	rec := deploymentRequestWithIfMatch(h, http.MethodPost, "/v1/deployments/install", body, `"rev:pkg:1"`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Retry-After"); got == "" {
		t.Fatalf("missing Retry-After header on 429 from Resolve: %v", rec.Header())
	}
}

func TestDeploymentRunExistingAssignment101TargetsWarmVsColdBudget(t *testing.T) {
	new101Lab := func(t *testing.T, warm bool, limits adapter.Limits) (*Handler, *kscapitest.Peer, adapter.ResourceRef, string) {
		t.Helper()
		const assignedCount = 101
		hostList := make([]map[string]any, 0, assignedCount)
		byName := make(map[string]map[string]any, assignedCount)
		for i := range assignedCount {
			host := fmt.Sprintf("existing-host-%03d", i)
			instance := fmt.Sprintf("existing-inst-%03d", i)
			hostList = append(hostList, map[string]any{
				"type": "params",
				"value": map[string]any{
					"HostName":    host,
					"Preliminary": false,
				},
			})
			byName[host] = map[string]any{
				"KLHST_WKS_HOSTNAME": host,
				"KLHST_INSTANCEID":   instance,
				"KLVSRV_ID":          0,
				"KLHST_WKS_GROUPID":  1,
				"KLHST_WKS_DN":       "Linux endpoint " + host,
				"KLHST_WKS_OS_NAME":  "Linux",
				"KLHST_WKS_PTYPE":    6,
				"KLHST_WKS_STATUS":   4,
			}
		}
		taskDataBytes, err := json.Marshal(map[string]any{
			"PxgRetVal": map[string]any{
				"TASKSCH_TYPE": 0,
				"TASK_INFO_PARAMS": map[string]any{
					"DisplayName":                     deploymentTestName,
					"PRTS_TASK_GROUPID":               -1,
					"PRTS_TASK_TARGET_COMPUTERS_TYPE": 1,
					"klprts-TaskScheduleSubtype":      256,
					"HostList":                        hostList,
				},
				"TASK_ADDITIONAL_PARAMS": map[string]any{
					"KLTSKDPL_PACKAGE_PRODUCT":              19,
					"KLTSK_RI_CHECK_OS":                     true,
					"KLTSK_RI_USE_NAGENT":                   true,
					"KLTSK_RI_USE_SHARE":                    false,
					"KLTSK_RI_USE_SHARE_SRV":                false,
					"KLTSK_RI_USE_SHARE_UA":                 false,
					"KLTSK_RU_REBOOT_IMMEDIATELY":           false,
					"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":        false,
					"KLTSK_RU_FORCE_APPS_CLOSED":            false,
					"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD": 0,
					"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":   0,
				},
			},
		})
		if err != nil {
			t.Fatalf("marshal task data: %v", err)
		}
		var (
			mu        sync.Mutex
			accSeq    int
			accessors = make(map[string][]map[string]any)
		)
		peer := kscapitest.NewPeer(t)
		peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
			switch call.Method {
			case "/api/v1.0/Session.StartSession":
				kscapitest.WriteSession(t, w, "run-101-session")
			case "/api/v1.0/Session.EndSession", "/api/v1.0/ChunkAccessor.Release":
				writeHTTPResponse(t, w, `{}`)
			case "/api/v1.0/HostGroup.GroupIdGroups":
				writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
			case "/api/v1.0/HostGroup.GroupIdUnassigned":
				writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
			case "/api/v1.0/HostGroup.GetGroupInfoEx":
				var in struct {
					ID int `json:"nGroupId"`
				}
				if decErr := json.Unmarshal(call.Body, &in); decErr != nil {
					t.Error(decErr)
				}
				writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"id":%d,"parentId":-1,"name":"Group %d","KLGRP_CHLDGRP_CNT":0,"KLGRP_CHLDHST_CNT":0}}`, in.ID, in.ID))
			case "/api/v1.0/PackagesApi.GetPackageInfo2":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLPKG_NPI_NAME":"linux-endpoint","KLPKG_NPI_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","KLPKG_NPI_PRODUCT_VERSION":"12.2","KLPKG_NPI_EXTRA_DATA":{"KLPKG_PLATFORM":6,"KLPKG_TYPE":1,"KLPKG_PRD_TYPE":2,"KLPKG_FORMAT":1}}}}`)
			case "/api/v1.0/HostGroup.FindHosts":
				var in struct {
					Filter string `json:"wstrFilter"`
				}
				if decErr := json.Unmarshal(call.Body, &in); decErr != nil {
					t.Errorf("decode FindHosts: %v", decErr)
					return
				}
				names := extractRequestedHosts(in.Filter)
				rows := make([]map[string]any, 0, len(names))
				for _, name := range names {
					rows = append(rows, byName[name])
				}
				mu.Lock()
				accSeq++
				accID := fmt.Sprintf("acc-101-%d", accSeq)
				accessors[accID] = rows
				mu.Unlock()
				writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"strAccessor":%q}`, len(rows), accID))
			case "/api/v1.0/ChunkAccessor.GetItemsChunk":
				var in struct {
					Accessor string `json:"strAccessor"`
					Start    int    `json:"nStart"`
					Count    int    `json:"nCount"`
				}
				if decErr := json.Unmarshal(call.Body, &in); decErr != nil {
					t.Errorf("decode GetItemsChunk: %v", decErr)
					return
				}
				mu.Lock()
				rows := accessors[in.Accessor]
				mu.Unlock()
				if in.Start >= len(rows) {
					kscapitest.WriteChunk(t, w, nil)
					return
				}
				end := min(in.Start+in.Count, len(rows))
				kscapitest.WriteChunk(t, w, rows[in.Start:end])
			case "/api/v1.0/Tasks.GetTaskGroup":
				writeHTTPResponse(t, w, `{"PxgRetVal":-1}`)
			case "/api/v1.0/Tasks.GetTask":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"TASK_UNIQUE_ID":"`+deploymentTestTaskID+`","TASK_NAME":"Remote Installation","DisplayName":"`+deploymentTestName+`","TASKID_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","TASKID_VERSION":"12.2"}}`)
			case "/api/v1.0/Tasks.GetTaskData":
				writeHTTPResponse(t, w, string(taskDataBytes))
			case "/api/v1.0/Tasks.GetTaskStartEvent":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"EVENT_TYPE":"PRTS_EVENT_NONE"}}`)
			case "/api/v1.0/Tasks.GetTaskStatistics2":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":0,"16":0,"32":0,"64":0,"KLTSK_NEED_RBT_CNT":0,"GNRL_COMPLETED_PERCENT":0}}`)
			case "/api/v1.0/Tasks.RunTask":
				writeHTTPResponse(t, w, `{}`)
			default:
				http.NotFound(w, r)
			}
		})
		key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
		if err != nil {
			t.Fatal(err)
		}
		ops := []string{"tasks.deployment.get", "tasks.deployment.run", "devices.get", "packages.deployment.get"}
		policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
			TargetGeneration:  workflowScope,
			AllowOperations:   ops,
			RequireIfMatchFor: []adapter.Impact{adapter.ImpactUpdate, adapter.ImpactDestructive},
		})
		if err != nil {
			t.Fatal(err)
		}
		newClient := func(l adapter.Limits) *adapter.Client {
			c, err := adapter.NewClient(adapter.Config{
				Endpoint:         peer.Endpoint(),
				TargetGeneration: workflowScope,
				ReferenceKey:     key,
				RootCAs:          peer.CertPool(),
				Limits:           l,
				Credentials: func(context.Context) (adapter.Credentials, error) {
					return adapter.PasswordCredentials("http-test-user", passwordCanary), nil
				},
				Authorize: policy.Authorize,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { closeHTTPTestClient(t, c) })
			return c
		}
		previewClient := newClient(adapter.Limits{MaxRPCs: 16})
		taskRef, err := previewClient.EncodeResourceRef(adapter.RefKindTask, deploymentTestTaskID)
		if err != nil {
			t.Fatal(err)
		}
		preview, err := previewClient.Deployments().PreviewTaskRun(t.Context(), taskRef, adapter.DeploymentRunInput{AssignmentMode: "existing_assignment"})
		if err != nil || !preview.CanRun {
			t.Fatalf("preview = %+v, err=%v", preview, err)
		}
		runClient := previewClient
		if !warm {
			runClient = newClient(limits)
		}
		h, err := NewHandler(HandlerConfig{
			Client:      runClient,
			BearerToken: bearerCanary,
			MaxInFlight: 4,
			MaxQueue:    4,
			Policy:      policy,
			Logger:      slog.New(slog.DiscardHandler),
		})
		if err != nil {
			t.Fatal(err)
		}
		return h, peer, taskRef, preview.ETag
	}

	t.Run("warm_session_succeeds", func(t *testing.T) {
		h, peer, taskRef, etag := new101Lab(t, true, adapter.Limits{MaxRPCs: 16})
		body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "existing_assignment"})
		callStart := len(peer.Calls())
		rec := deploymentRequestWithIfMatch(h, http.MethodPost, "/v1/tasks/"+taskRef.String()+"/deployment/run", body, etag)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("warm 101-target run = %d, want 202: %s", rec.Code, rec.Body.String())
		}
		if got := countHTTPCalls(peer.Calls()[callStart:], "/api/v1.0/Tasks.RunTask"); got != 1 {
			t.Fatalf("Tasks.RunTask calls = %d, want 1", got)
		}
	})

	t.Run("tight_budget_returns_429_before_run_task", func(t *testing.T) {
		// With MaxRPCs=15 and ReserveRPCs=2, 13 ordinary RPCs remain.
		// Step 10 Resolve uses 13 ordinary RPCs (including StartSession) and warms the session.
		// RunTask then uses 12 ordinary RPCs, leaving 1 ordinary (< 2 commit RPCs), so it returns 429 + Retry-After before Tasks.RunTask.
		h, peer, taskRef, etag := new101Lab(t, false, adapter.Limits{MaxRPCs: 15})
		body := jsonBody(t, adapter.DeploymentRunInput{AssignmentMode: "existing_assignment"})
		callStart := len(peer.Calls())
		rec := deploymentRequestWithIfMatch(h, http.MethodPost, "/v1/tasks/"+taskRef.String()+"/deployment/run", body, etag)
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("tight-budget 101-target run = %d, want 429: %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Retry-After"); got == "" {
			t.Fatalf("missing Retry-After header on 429: %v", rec.Header())
		}
		if got := countHTTPCalls(peer.Calls()[callStart:], "/api/v1.0/Tasks.RunTask"); got != 0 {
			t.Fatalf("Tasks.RunTask calls = %d, want 0", got)
		}
	})
}

func TestDeploymentManualInstallationColdSessionBudgets(t *testing.T) {
	newColdInstallLab := func(t *testing.T, hostCount int, limits adapter.Limits) (*Handler, *kscapitest.Peer, adapter.ManualInstallationInput, string) {
		t.Helper()
		type hostSpec struct{ host, instance string }
		hosts := make([]hostSpec, 0, hostCount)
		byName := make(map[string]map[string]any, hostCount)
		hostList := make([]map[string]any, 0, hostCount)
		for i := range hostCount {
			hs := hostSpec{
				host:     fmt.Sprintf("cold-host-%02d", i),
				instance: fmt.Sprintf("cold-inst-%02d", i),
			}
			hosts = append(hosts, hs)
			hostList = append(hostList, map[string]any{
				"type":  "params",
				"value": map[string]any{"HostName": hs.host, "Preliminary": false},
			})
			byName[hs.host] = map[string]any{
				"KLHST_WKS_HOSTNAME": hs.host,
				"KLHST_INSTANCEID":   hs.instance,
				"KLVSRV_ID":          0,
				"KLHST_WKS_GROUPID":  1,
				"KLHST_WKS_DN":       "Linux endpoint " + hs.host,
				"KLHST_WKS_OS_NAME":  "Linux",
				"KLHST_WKS_PTYPE":    6,
				"KLHST_WKS_STATUS":   4,
			}
		}
		taskDataBytes, err := json.Marshal(map[string]any{
			"PxgRetVal": map[string]any{
				"TASKSCH_TYPE": 0,
				"TASK_INFO_PARAMS": map[string]any{
					"DisplayName":                     deploymentTestName,
					"PRTS_TASK_GROUPID":               -1,
					"PRTS_TASK_TARGET_COMPUTERS_TYPE": 1,
					"klprts-TaskScheduleSubtype":      256,
					"HostList":                        hostList,
				},
				"TASK_ADDITIONAL_PARAMS": map[string]any{
					"KLTSKDPL_PACKAGE_PRODUCT":              19,
					"KLTSK_RI_CHECK_OS":                     true,
					"KLTSK_RI_USE_NAGENT":                   true,
					"KLTSK_RI_USE_SHARE":                    false,
					"KLTSK_RI_USE_SHARE_SRV":                false,
					"KLTSK_RI_USE_SHARE_UA":                 false,
					"KLTSK_RU_REBOOT_IMMEDIATELY":           false,
					"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":        false,
					"KLTSK_RU_FORCE_APPS_CLOSED":            false,
					"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD": 0,
					"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":   0,
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		var (
			mu        sync.Mutex
			accSeq    int
			accessors = make(map[string][]map[string]any)
		)
		peer := kscapitest.NewPeer(t)
		peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
			switch call.Method {
			case "/api/v1.0/Session.StartSession":
				kscapitest.WriteSession(t, w, "cold-install-session")
			case "/api/v1.0/Session.EndSession", "/api/v1.0/ChunkAccessor.Release":
				writeHTTPResponse(t, w, `{}`)
			case "/api/v1.0/HostGroup.GroupIdGroups":
				writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
			case "/api/v1.0/HostGroup.GroupIdUnassigned":
				writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
			case "/api/v1.0/PackagesApi.GetPackageInfo2":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLPKG_NPI_NAME":"linux-endpoint","KLPKG_NPI_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","KLPKG_NPI_PRODUCT_VERSION":"12.2","KLPKG_NPI_EXTRA_DATA":{"KLPKG_PLATFORM":6,"KLPKG_TYPE":1,"KLPKG_PRD_TYPE":2,"KLPKG_FORMAT":1}}}}`)
			case "/api/v1.0/HostGroup.FindHosts":
				var in struct {
					Filter string `json:"wstrFilter"`
				}
				if decErr := json.Unmarshal(call.Body, &in); decErr != nil {
					t.Errorf("decode FindHosts: %v", decErr)
					return
				}
				names := extractRequestedHosts(in.Filter)
				rows := make([]map[string]any, 0, len(names))
				for _, name := range names {
					rows = append(rows, byName[name])
				}
				mu.Lock()
				accSeq++
				accID := fmt.Sprintf("acc-cold-%d", accSeq)
				accessors[accID] = rows
				mu.Unlock()
				writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"strAccessor":%q}`, len(rows), accID))
			case "/api/v1.0/ChunkAccessor.GetItemsChunk":
				var in struct {
					Accessor string `json:"strAccessor"`
					Start    int    `json:"nStart"`
				}
				if decErr := json.Unmarshal(call.Body, &in); decErr != nil {
					t.Errorf("decode GetItemsChunk: %v", decErr)
					return
				}
				mu.Lock()
				rows := accessors[in.Accessor]
				mu.Unlock()
				if in.Start >= len(rows) {
					kscapitest.WriteChunk(t, w, nil)
					return
				}
				// Serve exactly 1 row per chunk to exercise worst-case chunk paging.
				kscapitest.WriteChunk(t, w, rows[in.Start:in.Start+1])
			case "/api/v1.0/Tasks.AddTask":
				writeHTTPResponse(t, w, `{"PxgRetVal":"`+deploymentTestTaskID+`"}`)
			case "/api/v1.0/Tasks.GetTaskGroup":
				writeHTTPResponse(t, w, `{"PxgRetVal":-1}`)
			case "/api/v1.0/Tasks.GetTask":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"TASK_UNIQUE_ID":"`+deploymentTestTaskID+`","TASK_NAME":"Remote Installation","DisplayName":"`+deploymentTestName+`","TASKID_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","TASKID_VERSION":"12.2"}}`)
			case "/api/v1.0/Tasks.GetTaskData":
				writeHTTPResponse(t, w, string(taskDataBytes))
			case "/api/v1.0/Tasks.GetTaskStartEvent":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"EVENT_TYPE":"PRTS_EVENT_NONE"}}`)
			case "/api/v1.0/Tasks.GetTaskStatistics2":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":0,"16":0,"32":0,"64":0,"KLTSK_NEED_RBT_CNT":0,"GNRL_COMPLETED_PERCENT":0}}`)
			default:
				http.NotFound(w, r)
			}
		})
		key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
		if err != nil {
			t.Fatal(err)
		}
		ops := []string{"deployments.install.create", "tasks.deployment.get", "devices.get", "packages.deployment.get"}
		policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
			TargetGeneration:  workflowScope,
			AllowOperations:   ops,
			RequireIfMatchFor: []adapter.Impact{adapter.ImpactUpdate, adapter.ImpactDestructive},
		})
		if err != nil {
			t.Fatal(err)
		}
		newClient := func(l adapter.Limits) *adapter.Client {
			c, err := adapter.NewClient(adapter.Config{
				Endpoint:         peer.Endpoint(),
				TargetGeneration: workflowScope,
				ReferenceKey:     key,
				RootCAs:          peer.CertPool(),
				Limits:           l,
				Credentials: func(context.Context) (adapter.Credentials, error) {
					return adapter.PasswordCredentials("http-test-user", passwordCanary), nil
				},
				Authorize: policy.Authorize,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { closeHTTPTestClient(t, c) })
			return c
		}
		previewClient := newClient(adapter.Limits{MaxRPCs: 16})
		pkgRef, err := previewClient.EncodeIntResourceRef(adapter.RefKindPackage, 19)
		if err != nil {
			t.Fatal(err)
		}
		refs := make([]adapter.DeviceRef, 0, len(hosts))
		for _, hs := range hosts {
			refs = append(refs, makeSignedTestDeviceRef(t, key, workflowScope, hs.host, hs.instance))
		}
		input := adapter.ManualInstallationInput{PackageRef: pkgRef, Name: deploymentTestName, TargetRefs: refs}
		preview, err := previewClient.Deployments().PreviewManualInstallation(t.Context(), input)
		if err != nil {
			t.Fatalf("preview error: %v", err)
		}
		coldClient := newClient(limits)
		h, err := NewHandler(HandlerConfig{
			Client:      coldClient,
			BearerToken: bearerCanary,
			MaxInFlight: 4,
			MaxQueue:    4,
			Policy:      policy,
			Logger:      slog.New(slog.DiscardHandler),
		})
		if err != nil {
			t.Fatal(err)
		}
		return h, peer, input, preview.ETag
	}

	t.Run("1_target_cold_succeeds_under_default_16", func(t *testing.T) {
		h, peer, input, etag := newColdInstallLab(t, 1, adapter.Limits{MaxRPCs: 16})
		callStart := len(peer.Calls())
		rec := deploymentRequestWithIfMatch(h, http.MethodPost, "/v1/deployments/install", jsonBody(t, input), etag)
		if rec.Code != http.StatusCreated {
			t.Fatalf("cold 1-target install = %d, want 201: %s", rec.Code, rec.Body.String())
		}
		if got := countHTTPCalls(peer.Calls()[callStart:], "/api/v1.0/Tasks.AddTask"); got != 1 {
			t.Fatalf("Tasks.AddTask calls = %d, want 1", got)
		}
	})

	t.Run("4_hosts_1_row_per_chunk_tight_budget_fails_before_add_task_with_429", func(t *testing.T) {
		h, peer, input, etag := newColdInstallLab(t, 4, adapter.Limits{MaxRPCs: 15})
		callStart := len(peer.Calls())
		rec := deploymentRequestWithIfMatch(h, http.MethodPost, "/v1/deployments/install", jsonBody(t, input), etag)
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("4-host 1-row/chunk install = %d, want 429: %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Retry-After"); got == "" {
			t.Fatalf("missing Retry-After header on 429: %v", rec.Header())
		}
		if got := countHTTPCalls(peer.Calls()[callStart:], "/api/v1.0/Tasks.AddTask"); got != 0 {
			t.Fatalf("Tasks.AddTask calls = %d, want 0", got)
		}
	})
}
