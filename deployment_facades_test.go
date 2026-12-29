package kscapiadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func newFacadeTestClient(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, call kscapitest.Call), limits Limits) (*Client, *kscapitest.Peer, ReferenceKey) {
	t.Helper()
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, handler)
	key, err := NewReferenceKey(bytes.Repeat([]byte{0x77}, 32))
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewCapabilityPolicy(CapabilityPolicyConfig{
		TargetGeneration: "facade-unit-gen",
		AllowOperations: []string{
			"packages.deployment.get",
			"tasks.deployment.get",
			"tasks.deployment.run",
			"deployments.install.create",
			"devices.get",
		},
		RequireIfMatchFor: []Impact{ImpactUpdate, ImpactDestructive},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewClient(Config{
		Endpoint:         peer.Endpoint(),
		TargetGeneration: "facade-unit-gen",
		ReferenceKey:     key,
		RootCAs:          peer.CertPool(),
		Limits:           limits,
		Authorize:        policy.Authorize,
		Credentials: func(context.Context) (Credentials, error) {
			return PasswordCredentials("facade-user", "pw"), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Close(context.Background()); err != nil {
			t.Errorf("close client: %v", err)
		}
	})
	return c, peer, key
}

func TestDeploymentsPackageAndManualInstallationFacades(t *testing.T) {
	const (
		hostName   = "facade-linux-01"
		instanceID = "facade-inst-01"
		taskID     = "facade-task-42"
		taskName   = "Facade Manual Install"
	)

	makeHandler := func(t *testing.T, platform int, secondPkg bool, hostCount int) func(http.ResponseWriter, *http.Request, kscapitest.Call) {
		t.Helper()
		var (
			mu        sync.Mutex
			accSeq    int
			accessors = make(map[string][]map[string]any)
		)
		byName := make(map[string]map[string]any, hostCount)
		hostList := make([]map[string]any, 0, hostCount)
		for i := range hostCount {
			name := hostName
			inst := instanceID
			if hostCount > 1 {
				name = fmt.Sprintf("facade-linux-%02d", i)
				inst = fmt.Sprintf("facade-inst-%02d", i)
			}
			hostList = append(hostList, map[string]any{
				"type":  "params",
				"value": map[string]any{"HostName": name, "Preliminary": false},
			})
			byName[name] = map[string]any{
				"KLHST_WKS_HOSTNAME": name,
				"KLHST_INSTANCEID":   inst,
				"KLVSRV_ID":          0,
				"KLHST_WKS_GROUPID":  1,
				"KLHST_WKS_DN":       "Linux " + name,
				"KLHST_WKS_OS_NAME":  "Linux",
				"KLHST_WKS_PTYPE":    platform,
				"KLHST_WKS_STATUS":   4,
			}
		}
		buildTaskData := func(extraPkg bool) string {
			additional := map[string]any{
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
			}
			if extraPkg {
				additional["KLTSKDPL_PACKAGE_NAGENT"] = 20
			}
			raw, err := json.Marshal(map[string]any{
				"PxgRetVal": map[string]any{
					"TASKSCH_TYPE": 0,
					"TASK_INFO_PARAMS": map[string]any{
						"DisplayName":                     taskName,
						"PRTS_TASK_GROUPID":               -1,
						"PRTS_TASK_TARGET_COMPUTERS_TYPE": 1,
						"klprts-TaskScheduleSubtype":      256,
						"HostList":                        hostList,
					},
					"TASK_ADDITIONAL_PARAMS": additional,
				},
			})
			if err != nil {
				t.Fatalf("marshal task data: %v", err)
			}
			return string(raw)
		}
		return func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
			switch r.URL.Path {
			case "/api/v1.0/Session.StartSession":
				kscapitest.WriteSession(t, w, "facade-sess")
			case "/api/v1.0/Session.EndSession", "/api/v1.0/ChunkAccessor.Release":
				writeDeploymentResponse(t, w, `{}`)
			case "/api/v1.0/HostGroup.GroupIdGroups":
				writeDeploymentResponse(t, w, `{"PxgRetVal":0}`)
			case "/api/v1.0/HostGroup.GroupIdUnassigned":
				writeDeploymentResponse(t, w, `{"PxgRetVal":1}`)
			case "/api/v1.0/PackagesApi.GetPackageInfo2":
				writeDeploymentResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLPKG_NPI_NAME":"linux-endpoint","KLPKG_NPI_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","KLPKG_NPI_PRODUCT_VERSION":"12.2","KLPKG_NPI_EXTRA_DATA":{"KLPKG_PLATFORM":6,"KLPKG_TYPE":1,"KLPKG_PRD_TYPE":2,"KLPKG_FORMAT":1}}}}`)
			case "/api/v1.0/HostGroup.FindHosts":
				var in struct {
					Filter string `json:"wstrFilter"`
				}
				if err := json.Unmarshal(call.Body, &in); err != nil {
					t.Errorf("decode FindHosts: %v", err)
					return
				}
				rows := make([]map[string]any, 0, len(byName))
				for name, row := range byName {
					if strings.Contains(in.Filter, `"`+name+`"`) {
						rows = append(rows, row)
					}
				}
				mu.Lock()
				accSeq++
				accID := fmt.Sprintf("facade-acc-%d", accSeq)
				accessors[accID] = rows
				mu.Unlock()
				writeDeploymentResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"strAccessor":%q}`, len(rows), accID))
			case "/api/v1.0/ChunkAccessor.GetItemsChunk":
				var in struct {
					Accessor string `json:"strAccessor"`
					Start    int    `json:"nStart"`
					Count    int    `json:"nCount"`
				}
				if err := json.Unmarshal(call.Body, &in); err != nil {
					t.Errorf("decode GetItemsChunk: %v", err)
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
				if hostCount > 1 {
					end = in.Start + 1
				}
				kscapitest.WriteChunk(t, w, rows[in.Start:end])
			case "/api/v1.0/Tasks.AddTask":
				writeDeploymentResponse(t, w, `{"PxgRetVal":"`+taskID+`"}`)
			case "/api/v1.0/Tasks.GetTaskGroup":
				writeDeploymentResponse(t, w, `{"PxgRetVal":-1}`)
			case "/api/v1.0/Tasks.GetTask":
				writeDeploymentResponse(t, w, `{"PxgRetVal":{"TASK_UNIQUE_ID":"`+taskID+`","TASK_NAME":"Remote Installation","DisplayName":"`+taskName+`","TASKID_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","TASKID_VERSION":"12.2"}}`)
			case "/api/v1.0/Tasks.GetTaskData":
				writeDeploymentResponse(t, w, buildTaskData(secondPkg))
			case "/api/v1.0/Tasks.GetTaskStartEvent":
				writeDeploymentResponse(t, w, `{"PxgRetVal":{"EVENT_TYPE":"PRTS_EVENT_NONE"}}`)
			case "/api/v1.0/Tasks.GetTaskStatistics2":
				writeDeploymentResponse(t, w, `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":0,"16":0,"32":0,"64":0,"KLTSK_NEED_RBT_CNT":0,"GNRL_COMPLETED_PERCENT":0}}`)
			default:
				http.NotFound(w, r)
			}
		}
	}

	t.Run("package_and_create_receipt", func(t *testing.T) {
		c, peer, key := newFacadeTestClient(t, makeHandler(t, 6, false, 1), Limits{})
		pkgRef, err := c.EncodeIntResourceRef(RefKindPackage, 19)
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := c.Deployments().Package(t.Context(), pkgRef)
		if err != nil {
			t.Fatalf("Package: %v", err)
		}
		if pkg.Platform != "linux" || pkg.ProductVersion != "12.2" || pkg.ETag == "" {
			t.Fatalf("unexpected package: %+v", pkg)
		}
		devRef, err := encodeDeviceRef(key, c.generation, hostName, instanceID)
		if err != nil {
			t.Fatal(err)
		}
		input := ManualInstallationInput{PackageRef: pkgRef, Name: taskName, TargetRefs: []DeviceRef{devRef}}
		preview, err := c.Deployments().PreviewManualInstallation(t.Context(), input)
		if err != nil || !preview.CanCreate || !preview.WouldBeAllowed {
			t.Fatalf("PreviewManualInstallation = %+v, err=%v", preview, err)
		}
		receipt, err := c.Deployments().CreateManualInstallation(t.Context(), input, preview.ETag)
		if err != nil {
			t.Fatalf("CreateManualInstallation: %v", err)
		}
		if receipt.Ref.IsZero() || receipt.State != "created_not_started" || receipt.Schedule != "manual" || receipt.StartRequested || receipt.ExecutionHistory != "none_observed" {
			t.Fatalf("unexpected receipt: %+v", receipt)
		}
		if got := countFacadeCalls(peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 1 {
			t.Fatalf("AddTask calls = %d, want 1", got)
		}
	})

	t.Run("second_saved_package_returns_outcome_unknown", func(t *testing.T) {
		c, _, key := newFacadeTestClient(t, makeHandler(t, 6, true, 1), Limits{})
		pkgRef, err := c.EncodeIntResourceRef(RefKindPackage, 19)
		if err != nil {
			t.Fatal(err)
		}
		devRef, err := encodeDeviceRef(key, c.generation, hostName, instanceID)
		if err != nil {
			t.Fatal(err)
		}
		input := ManualInstallationInput{PackageRef: pkgRef, Name: taskName, TargetRefs: []DeviceRef{devRef}}
		preview, err := c.Deployments().PreviewManualInstallation(t.Context(), input)
		if err != nil || !preview.CanCreate {
			t.Fatalf("preview = %+v, err=%v", preview, err)
		}
		receipt, err := c.Deployments().CreateManualInstallation(t.Context(), input, preview.ETag)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != ErrOutcomeUnknown {
			t.Fatalf("err = %v, want ErrOutcomeUnknown", err)
		}
		if receipt.Ref.IsZero() {
			t.Fatal("expected created task ref on ErrOutcomeUnknown receipt")
		}
	})

	t.Run("incompatible_platform_with_tight_budget_returns_invalid_request", func(t *testing.T) {
		// Windows platform (0) mismatches Linux package (6).
		// With MaxRPCs=10 (9 ordinary), preview fits (StartSession + Package + FindHosts + GetItemsChunk + GroupIdGroups + GroupIdUnassigned = 6),
		// leaving 3 ordinary RPCs (< 7 commit+verify). Semantic incompatibility MUST win over budget shortfall.
		c, peer, key := newFacadeTestClient(t, makeHandler(t, 0, false, 1), Limits{MaxRPCs: 10})
		pkgRef, err := c.EncodeIntResourceRef(RefKindPackage, 19)
		if err != nil {
			t.Fatal(err)
		}
		devRef, err := encodeDeviceRef(key, c.generation, hostName, instanceID)
		if err != nil {
			t.Fatal(err)
		}
		input := ManualInstallationInput{PackageRef: pkgRef, Name: taskName, TargetRefs: []DeviceRef{devRef}}
		preview, err := c.Deployments().PreviewManualInstallation(t.Context(), input)
		if err != nil {
			t.Fatalf("preview err = %v", err)
		}
		if preview.CanCreate || preview.BlockingReason != "package_platform_is_incompatible_or_unknown" {
			t.Fatalf("preview = %+v, want package_platform_is_incompatible_or_unknown", preview)
		}
		_, err = c.Deployments().CreateManualInstallation(t.Context(), input, preview.ETag)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != ErrInvalidRequest {
			t.Fatalf("err = %v, want ErrInvalidRequest (semantic error before budget shortfall)", err)
		}
		if got := countFacadeCalls(peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 0 {
			t.Fatalf("AddTask calls = %d, want 0", got)
		}
	})

	t.Run("cold_session_1_target_succeeds_under_default_16", func(t *testing.T) {
		previewClient, _, key := newFacadeTestClient(t, makeHandler(t, 6, false, 1), Limits{MaxRPCs: 16})
		pkgRef, err := previewClient.EncodeIntResourceRef(RefKindPackage, 19)
		if err != nil {
			t.Fatal(err)
		}
		devRef, err := encodeDeviceRef(key, previewClient.generation, hostName, instanceID)
		if err != nil {
			t.Fatal(err)
		}
		input := ManualInstallationInput{PackageRef: pkgRef, Name: taskName, TargetRefs: []DeviceRef{devRef}}
		preview, err := previewClient.Deployments().PreviewManualInstallation(t.Context(), input)
		if err != nil || !preview.CanCreate {
			t.Fatalf("preview = %+v, err=%v", preview, err)
		}
		coldClient, coldPeer, _ := newFacadeTestClient(t, makeHandler(t, 6, false, 1), Limits{MaxRPCs: 16})
		receipt, err := coldClient.Deployments().CreateManualInstallation(t.Context(), input, preview.ETag)
		if err != nil {
			t.Fatalf("cold 1-target CreateManualInstallation: %v", err)
		}
		if receipt.Ref.IsZero() || receipt.State != "created_not_started" {
			t.Fatalf("unexpected receipt: %+v", receipt)
		}
		if got := countFacadeCalls(coldPeer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 1 {
			t.Fatalf("AddTask calls = %d, want 1", got)
		}
	})

	t.Run("cold_session_4_hosts_1_row_per_chunk_fails_before_add_task", func(t *testing.T) {
		const hostCount = 4
		previewClient, _, key := newFacadeTestClient(t, makeHandler(t, 6, false, hostCount), Limits{MaxRPCs: 16})
		pkgRef, err := previewClient.EncodeIntResourceRef(RefKindPackage, 19)
		if err != nil {
			t.Fatal(err)
		}
		refs := make([]DeviceRef, 0, hostCount)
		for i := range hostCount {
			ref, err := encodeDeviceRef(key, previewClient.generation, fmt.Sprintf("facade-linux-%02d", i), fmt.Sprintf("facade-inst-%02d", i))
			if err != nil {
				t.Fatal(err)
			}
			refs = append(refs, ref)
		}
		input := ManualInstallationInput{PackageRef: pkgRef, Name: taskName, TargetRefs: refs}
		preview, err := previewClient.Deployments().PreviewManualInstallation(t.Context(), input)
		if err != nil {
			t.Fatalf("preview err = %v", err)
		}
		coldClient, coldPeer, _ := newFacadeTestClient(t, makeHandler(t, 6, false, hostCount), Limits{MaxRPCs: 16})
		_, err = coldClient.Deployments().CreateManualInstallation(t.Context(), input, preview.ETag)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != ErrBudgetExceeded {
			t.Fatalf("cold 4-host 1-row/chunk err = %v, want ErrBudgetExceeded", err)
		}
		if got := countFacadeCalls(coldPeer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 0 {
			t.Fatalf("AddTask calls = %d, want 0", got)
		}
	})

	t.Run("budget_shortfall_returns_budget_exceeded_before_add_task", func(t *testing.T) {
		c, peer, key := newFacadeTestClient(t, makeHandler(t, 6, false, 1), Limits{MaxRPCs: 10})
		pkgRef, err := c.EncodeIntResourceRef(RefKindPackage, 19)
		if err != nil {
			t.Fatal(err)
		}
		devRef, err := encodeDeviceRef(key, c.generation, hostName, instanceID)
		if err != nil {
			t.Fatal(err)
		}
		input := ManualInstallationInput{PackageRef: pkgRef, Name: taskName, TargetRefs: []DeviceRef{devRef}}
		preview, err := c.Deployments().PreviewManualInstallation(t.Context(), input)
		if err != nil {
			t.Fatalf("preview err = %v", err)
		}
		if preview.CanCreate || preview.BlockingReason != "insufficient_rpc_budget" {
			t.Fatalf("preview = %+v, want insufficient_rpc_budget", preview)
		}
		_, err = c.Deployments().CreateManualInstallation(t.Context(), input, preview.ETag)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != ErrBudgetExceeded {
			t.Fatalf("err = %v, want ErrBudgetExceeded", err)
		}
		if got := countFacadeCalls(peer.Calls(), "/api/v1.0/Tasks.AddTask"); got != 0 {
			t.Fatalf("AddTask calls = %d, want 0", got)
		}
	})
}

func TestDeploymentsRunTask101TargetsAndErrors(t *testing.T) {
	const (
		taskID   = "facade-run-101"
		taskName = "Run 101 Fixed"
	)

	new101Handler := func(t *testing.T, onRunTask func(http.ResponseWriter)) func(http.ResponseWriter, *http.Request, kscapitest.Call) {
		t.Helper()
		const count = 101
		hostList := make([]map[string]any, 0, count)
		byName := make(map[string]map[string]any, count)
		for i := range count {
			h := fmt.Sprintf("r101-host-%03d", i)
			inst := fmt.Sprintf("r101-inst-%03d", i)
			hostList = append(hostList, map[string]any{
				"type":  "params",
				"value": map[string]any{"HostName": h, "Preliminary": false},
			})
			byName[h] = map[string]any{
				"KLHST_WKS_HOSTNAME": h,
				"KLHST_INSTANCEID":   inst,
				"KLVSRV_ID":          0,
				"KLHST_WKS_GROUPID":  1,
				"KLHST_WKS_DN":       "Linux " + h,
				"KLHST_WKS_OS_NAME":  "Linux",
				"KLHST_WKS_PTYPE":    6,
				"KLHST_WKS_STATUS":   4,
			}
		}
		taskData, err := json.Marshal(map[string]any{
			"PxgRetVal": map[string]any{
				"TASKSCH_TYPE": 0,
				"TASK_INFO_PARAMS": map[string]any{
					"DisplayName":                     taskName,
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
		return func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
			switch r.URL.Path {
			case "/api/v1.0/Session.StartSession":
				kscapitest.WriteSession(t, w, "r101-sess")
			case "/api/v1.0/Session.EndSession", "/api/v1.0/ChunkAccessor.Release":
				writeDeploymentResponse(t, w, `{}`)
			case "/api/v1.0/HostGroup.GroupIdGroups":
				writeDeploymentResponse(t, w, `{"PxgRetVal":0}`)
			case "/api/v1.0/HostGroup.GroupIdUnassigned":
				writeDeploymentResponse(t, w, `{"PxgRetVal":1}`)
			case "/api/v1.0/PackagesApi.GetPackageInfo2":
				writeDeploymentResponse(t, w, `{"PxgRetVal":{"type":"params","value":{"KLPKG_NPI_NAME":"linux-endpoint","KLPKG_NPI_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","KLPKG_NPI_PRODUCT_VERSION":"12.2","KLPKG_NPI_EXTRA_DATA":{"KLPKG_PLATFORM":6,"KLPKG_TYPE":1,"KLPKG_PRD_TYPE":2,"KLPKG_FORMAT":1}}}}`)
			case "/api/v1.0/HostGroup.FindHosts":
				var in struct {
					Filter string `json:"wstrFilter"`
				}
				if err := json.Unmarshal(call.Body, &in); err != nil {
					t.Errorf("decode FindHosts: %v", err)
					return
				}
				rows := make([]map[string]any, 0, 100)
				for i := range count {
					name := fmt.Sprintf("r101-host-%03d", i)
					if strings.Contains(in.Filter, `"`+name+`"`) {
						rows = append(rows, byName[name])
					}
				}
				mu.Lock()
				accSeq++
				accID := fmt.Sprintf("r101-acc-%d", accSeq)
				accessors[accID] = rows
				mu.Unlock()
				writeDeploymentResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"strAccessor":%q}`, len(rows), accID))
			case "/api/v1.0/ChunkAccessor.GetItemsChunk":
				var in struct {
					Accessor string `json:"strAccessor"`
					Start    int    `json:"nStart"`
					Count    int    `json:"nCount"`
				}
				if err := json.Unmarshal(call.Body, &in); err != nil {
					t.Errorf("decode GetItemsChunk: %v", err)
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
				writeDeploymentResponse(t, w, `{"PxgRetVal":-1}`)
			case "/api/v1.0/Tasks.GetTask":
				writeDeploymentResponse(t, w, `{"PxgRetVal":{"TASK_UNIQUE_ID":"`+taskID+`","TASK_NAME":"Remote Installation","DisplayName":"`+taskName+`","TASKID_PRODUCT_NAME":"Kaspersky Endpoint Security for Linux","TASKID_VERSION":"12.2"}}`)
			case "/api/v1.0/Tasks.GetTaskData":
				writeDeploymentResponse(t, w, string(taskData))
			case "/api/v1.0/Tasks.GetTaskStartEvent":
				writeDeploymentResponse(t, w, `{"PxgRetVal":{"EVENT_TYPE":"PRTS_EVENT_NONE"}}`)
			case "/api/v1.0/Tasks.GetTaskStatistics2":
				writeDeploymentResponse(t, w, `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":0,"16":0,"32":0,"64":0,"KLTSK_NEED_RBT_CNT":0,"GNRL_COMPLETED_PERCENT":0}}`)
			case "/api/v1.0/Tasks.RunTask":
				if onRunTask != nil {
					onRunTask(w)
					return
				}
				writeDeploymentResponse(t, w, `{}`)
			default:
				http.NotFound(w, r)
			}
		}
	}

	t.Run("warm_succeeds_under_default_16", func(t *testing.T) {
		c, peer, _ := newFacadeTestClient(t, new101Handler(t, nil), Limits{MaxRPCs: 16})
		ref, err := c.EncodeResourceRef(RefKindTask, taskID)
		if err != nil {
			t.Fatal(err)
		}
		input := DeploymentRunInput{AssignmentMode: "existing_assignment"}
		preview, err := c.Deployments().PreviewTaskRun(t.Context(), ref, input)
		if err != nil || !preview.CanRun || preview.SelectedCount != 101 {
			t.Fatalf("preview = %+v, err=%v", preview, err)
		}
		if err := c.Deployments().RunTask(t.Context(), ref, input, preview.ETag); err != nil {
			t.Fatalf("warm RunTask: %v", err)
		}
		if got := countFacadeCalls(peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 1 {
			t.Fatalf("RunTask calls = %d, want 1", got)
		}
	})

	t.Run("cold_returns_budget_exceeded_before_run_task", func(t *testing.T) {
		previewClient, _, _ := newFacadeTestClient(t, new101Handler(t, nil), Limits{MaxRPCs: 16})
		ref, err := previewClient.EncodeResourceRef(RefKindTask, taskID)
		if err != nil {
			t.Fatal(err)
		}
		input := DeploymentRunInput{AssignmentMode: "existing_assignment"}
		preview, err := previewClient.Deployments().PreviewTaskRun(t.Context(), ref, input)
		if err != nil || !preview.CanRun {
			t.Fatalf("preview = %+v, err=%v", preview, err)
		}
		coldClient, coldPeer, _ := newFacadeTestClient(t, new101Handler(t, nil), Limits{MaxRPCs: 16})
		err = coldClient.Deployments().RunTask(t.Context(), ref, input, preview.ETag)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != ErrBudgetExceeded {
			t.Fatalf("cold RunTask err = %v, want ErrBudgetExceeded", err)
		}
		if got := countFacadeCalls(coldPeer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 0 {
			t.Fatalf("RunTask calls = %d, want 0", got)
		}
	})

	t.Run("lost_run_reply_returns_upstream_or_outcome_unknown", func(t *testing.T) {
		dropReply := func(w http.ResponseWriter) {
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("ResponseWriter does not support Hijack")
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_ = conn.Close()
		}
		c, peer, _ := newFacadeTestClient(t, new101Handler(t, dropReply), Limits{MaxRPCs: 16})
		ref, err := c.EncodeResourceRef(RefKindTask, taskID)
		if err != nil {
			t.Fatal(err)
		}
		input := DeploymentRunInput{AssignmentMode: "existing_assignment"}
		preview, err := c.Deployments().PreviewTaskRun(t.Context(), ref, input)
		if err != nil || !preview.CanRun {
			t.Fatalf("preview = %+v, err=%v", preview, err)
		}
		err = c.Deployments().RunTask(t.Context(), ref, input, preview.ETag)
		if err == nil {
			t.Fatal("expected error when Tasks.RunTask reply is dropped")
		}
		var apiErr *Error
		if errors.As(err, &apiErr) && apiErr.Code == ErrBudgetExceeded {
			t.Fatalf("dropped reply misclassified as ErrBudgetExceeded: %v", err)
		}
		if got := countFacadeCalls(peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 1 {
			t.Fatalf("RunTask calls = %d, want 1", got)
		}
	})

	t.Run("pxg_error_returns_not_found_not_outcome_unknown", func(t *testing.T) {
		writePxgError := func(w http.ResponseWriter) {
			writeDeploymentResponse(t, w, `{"PxgError":{"code":1186,"module":"KLSTD","subcode":0}}`)
		}
		c, peer, _ := newFacadeTestClient(t, new101Handler(t, writePxgError), Limits{MaxRPCs: 16})
		ref, err := c.EncodeResourceRef(RefKindTask, taskID)
		if err != nil {
			t.Fatal(err)
		}
		input := DeploymentRunInput{AssignmentMode: "existing_assignment"}
		preview, err := c.Deployments().PreviewTaskRun(t.Context(), ref, input)
		if err != nil || !preview.CanRun {
			t.Fatalf("preview = %+v, err=%v", preview, err)
		}
		err = c.Deployments().RunTask(t.Context(), ref, input, preview.ETag)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != ErrNotFound {
			t.Fatalf("PxgError 1186 RunTask err = %v, want ErrNotFound", err)
		}
		if got := countFacadeCalls(peer.Calls(), "/api/v1.0/Tasks.RunTask"); got != 1 {
			t.Fatalf("RunTask calls = %d, want 1", got)
		}
	})
}

func TestAuthorizeDeploymentWriteFailsClosedWithoutGroupRoots(t *testing.T) {
	c, _, _ := newFacadeTestClient(t, func(w http.ResponseWriter, _ *http.Request, _ kscapitest.Call) {
		http.NotFound(w, nil)
	}, Limits{})
	assignment := DeploymentAssignment{
		Kind:         "unknown",
		hasTaskGroup: true,
		taskGroupID:  30,
	}
	err := c.Deployments().authorizeDeploymentWrite(t.Context(), OpRunDeploymentTask, 1, &assignment, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != ErrUpstreamError {
		t.Fatalf("err = %v, want ErrUpstreamError (not ErrInvalidReference)", err)
	}
}

func countFacadeCalls(calls []kscapitest.Call, method string) int {
	n := 0
	for _, call := range calls {
		if call.Method == method {
			n++
		}
	}
	return n
}
