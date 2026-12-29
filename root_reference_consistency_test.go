package kscapiadapter_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestTaskSearchGroupReferencesMatchRootsAcrossNativeIDLayouts(t *testing.T) {
	for _, tc := range []struct {
		name       string
		managedID  int
		unassigned int
	}{
		{name: "canonical 0 and 1", managedID: 0, unassigned: 1},
		{name: "server assigned 20 and 21", managedID: 20, unassigned: 21},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolvedByOperation := make(map[adapter.Operation][]int)
			authorize := func(_ context.Context, intent adapter.Intent) error {
				if intent.ResolvedGroupID != nil {
					resolvedByOperation[intent.Operation] = append(resolvedByOperation[intent.Operation], *intent.ResolvedGroupID)
				}
				return nil
			}
			rows := []string{workflowTaskRow(tc.managedID), workflowTaskRow(tc.unassigned)}
			currentSearchGroupID := tc.managedID
			c, _ := newWorkflowClient(t, workflowKey(t), authorize, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
				switch call.Method {
				case "/api/v1.0/HostGroup.GroupIdGroups":
					writeResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d}`, tc.managedID))
					return true
				case "/api/v1.0/HostGroup.GroupIdUnassigned":
					writeResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d}`, tc.unassigned))
					return true
				case "/api/v1.0/HostGroup.GetGroupInfoEx":
					var request struct {
						ID *int `json:"nGroupId"`
					}
					if err := json.Unmarshal(call.Body, &request); err != nil || request.ID == nil {
						t.Errorf("decode group request: %v", err)
						return false
					}
					name := "Managed root"
					if *request.ID == tc.unassigned {
						name = "Unassigned root"
					}
					if strings.Contains(string(call.Body), `"id","name"`) {
						kscapitest.WriteGroupInfo(t, w, call, name)
					} else {
						writeResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"id":%d,"name":%q,"KLGRP_CHLDGRP_CNT":0,"KLGRP_CHLDHST_CNT":0}}`, *request.ID, name))
					}
					return true
				case "/api/v1.0/HostGroup.FindHosts":
					writeResponse(t, w, `{"PxgRetVal":1,"strAccessor":"devices"}`)
					return true
				case "/api/v1.0/HostGroup.GetHostInfo":
					writeResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"host","KLHST_INSTANCEID":"agent","KLHST_WKS_GROUPID":%d,"KLVSRV_ID":0}}`, currentSearchGroupID))
					return true
				case "/api/v1.0/ChunkAccessor.GetItemsChunk":
					writeResponse(t, w, fmt.Sprintf(`{"PxgRetVal":1,"pChunk":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"KLHST_WKS_HOSTNAME":"host","KLHST_INSTANCEID":"agent","KLHST_WKS_GROUPID":%d,"KLVSRV_ID":0}}]}}`, currentSearchGroupID))
					return true
				case "/api/v1.0/ChunkAccessor.Release":
					writeResponse(t, w, `{}`)
					return true
				}
				return workflowViewRoute(t, w, call, rows, len(rows))
			})
			defer closeAdapterClient(t, c)

			roots, err := c.Groups().Roots(t.Context())
			if err != nil || len(roots.Items) != 2 {
				t.Fatalf("Roots = %+v, %v", roots, err)
			}
			byRole := map[adapter.RootRole]adapter.GroupRoot{}
			for _, root := range roots.Items {
				parsed, parseErr := adapter.ParseGroupRef(root.Ref.String())
				if parseErr != nil || parsed != root.Ref {
					t.Errorf("ParseGroupRef(%q) = %v, %v; want exact root reference", root.Ref, parsed, parseErr)
				}
				wantID := tc.managedID
				if root.Role == adapter.RoleUnassigned {
					wantID = tc.unassigned
				}
				if gotID, ok := c.ResolveGroupID(root.Ref.String()); !ok || gotID != int64(wantID) {
					t.Errorf("ResolveGroupID(%s) = %d, %v; want %d", root.Role, gotID, ok, wantID)
				}
				byRole[root.Role] = root
			}
			for _, role := range []adapter.RootRole{adapter.RoleManaged, adapter.RoleUnassigned} {
				if role == adapter.RoleManaged {
					currentSearchGroupID = tc.managedID
				} else {
					currentSearchGroupID = tc.unassigned
				}
				devicePage, searchErr := c.Devices().Search(t.Context(), adapter.DeviceQuery{Group: byRole[role].Ref, Fields: []adapter.DeviceField{adapter.DeviceGroupField}, Limit: 1})
				if searchErr != nil || len(devicePage.Items) != 1 || devicePage.Items[0].Group == nil || devicePage.Items[0].Group.Ref != byRole[role].Ref {
					t.Errorf("Devices.Search group %s = %+v, %v; want its signed root ref", role, devicePage, searchErr)
					continue
				}
				if devicePage.Items[0].Ref == nil {
					t.Errorf("Devices.Search group %s returned no device ref", role)
					continue
				}
				device, getErr := c.Devices().Get(t.Context(), *devicePage.Items[0].Ref, []adapter.DeviceField{adapter.DeviceGroupField})
				if getErr != nil || device.Group == nil || device.Group.Ref != byRole[role].Ref {
					t.Errorf("Devices.Get group %s = %+v, %v; want its signed root ref", role, device, getErr)
				}
			}
			page, err := c.Tasks().Search(t.Context(), adapter.TaskSearch{})
			if err != nil || len(page.Items) != 2 {
				t.Fatalf("Tasks.Search = %+v, %v", page, err)
			}
			wantRoles := []adapter.RootRole{adapter.RoleManaged, adapter.RoleUnassigned}
			for i, item := range page.Items {
				if item.GroupRef == nil || *item.GroupRef != byRole[wantRoles[i]].Ref {
					t.Errorf("task group ref %d = %v, want the signed %s root ref %v", i, item.GroupRef, wantRoles[i], byRole[wantRoles[i]].Ref)
					continue
				}
				view, getErr := c.Groups().Get(t.Context(), *item.GroupRef)
				if getErr != nil || view.Ref != byRole[wantRoles[i]].Ref || view.Name != byRole[wantRoles[i]].DisplayName {
					t.Errorf("Get task group %s = %+v, %v", wantRoles[i], view, getErr)
				}
			}
			if !slices.Equal(resolvedByOperation[adapter.OpSearchTasks], []int{tc.managedID, tc.unassigned}) {
				t.Errorf("task group IDs were not authorized on each search: %v", resolvedByOperation[adapter.OpSearchTasks])
			}
			if !slices.Equal(resolvedByOperation[adapter.OpGetGroup], []int{tc.managedID, tc.unassigned}) {
				t.Errorf("Get did not repeat authorization for current root IDs: %v", resolvedByOperation[adapter.OpGetGroup])
			}
		})
	}
}

func TestGroupRootReferenceChecksCurrentNativeRoleID(t *testing.T) {
	managedID := 20
	unassignedID := 21
	c, peer := newWorkflowClient(t, workflowKey(t), nil, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d}`, managedID))
			return true
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d}`, unassignedID))
			return true
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			kscapitest.WriteGroupInfo(t, w, call, "Managed root")
			return true
		}
		return false
	})
	defer closeAdapterClient(t, c)

	roots, err := c.Groups().Roots(t.Context())
	if err != nil || len(roots.Items) != 2 {
		t.Fatalf("Roots = %+v, %v", roots, err)
	}
	detailsBefore := count(peer.Calls(), "/api/v1.0/HostGroup.GetGroupInfoEx")
	managedID = 22
	if _, err := c.Groups().Get(t.Context(), roots.Items[0].Ref); !isWorkflowCode(err, adapter.ErrNotFound) {
		t.Fatalf("Get stale native root ref error = %v, want not_found", err)
	}
	if got := count(peer.Calls(), "/api/v1.0/HostGroup.GetGroupInfoEx"); got != detailsBefore {
		t.Fatalf("stale root reference triggered %d detail reads", got-detailsBefore)
	}
}

func TestTaskSearchPreloadsRootsBeforeUsingCleanupRPCReserve(t *testing.T) {
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "task-root-budget-session")
		case "/api/v1.0/Session.EndSession":
			writeResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeResponse(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeResponse(t, w, `{"PxgRetVal":1}`)
		default:
			workflowViewRoute(t, w, call, []string{workflowTaskRow(0)}, 1)
		}
	})
	key := workflowKey(t)
	client, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: workflowGeneration, ReferenceKey: key,
		RootCAs: peer.CertPool(), ServiceMode: true, Authorize: allowAllIntents,
		Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("reader", "pw"), nil
		},
		Limits: adapter.Limits{MaxRPCs: 7},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer closeAdapterClient(t, client)

	page, err := client.Tasks().Search(t.Context(), adapter.TaskSearch{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("Search at MaxRPCs=7 = %+v, %v", page, err)
	}

	indices := make(map[string]int)
	for i, call := range peer.Calls() {
		if call.Method == "/api/v1.0/HostGroup.GroupIdGroups" || call.Method == "/api/v1.0/HostGroup.GroupIdUnassigned" || call.Method == "/api/v1.0/SrvView.ResetIterator" || call.Method == "/api/v1.0/SrvView.ReleaseIterator" {
			indices[call.Method] = i
		}
	}
	reset, hasReset := indices["/api/v1.0/SrvView.ResetIterator"]
	release, hasRelease := indices["/api/v1.0/SrvView.ReleaseIterator"]
	if !hasReset || !hasRelease || indices["/api/v1.0/HostGroup.GroupIdGroups"] >= reset || indices["/api/v1.0/HostGroup.GroupIdUnassigned"] >= reset || release <= reset {
		t.Fatalf("root lookups must precede the task iterator, with release after it: %+v", indices)
	}
}
