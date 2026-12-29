package kscapiadapter_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const workflowAccountRow = `{"type":"params","value":{"ul_binId":{"type":"binary","value":"AAECAwQFBgcICQoLDA0ODw=="},"ul_nVServer":0,"ul_bUser":true,"ul_wstrSamAccountName":"j.doe","ul_wstrPrincipalName":"j.doe@example.invalid","ul_wstrDisplayName":"J Doe","ul_wstrDomainSAM":"SALES","ul_wstrMail":"never-return"}}`

func TestWorkflowDeviceAccountsKeepOwnerAndSessionFiltersDistinct(t *testing.T) {
	key := workflowKey(t)
	group := createSearchGroupRef(t, key, workflowGeneration, allowAllIntents)
	var accountFilter string
	var deviceFilters []string
	c, peer := newWorkflowClient(t, key, nil, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/SrvView.ResetIterator":
			accountFilter = string(call.Body)
			return workflowViewRoute(t, w, call, []string{workflowAccountRow}, 2)
		case "/api/v1.0/SrvView.GetRecordCount", "/api/v1.0/SrvView.GetRecordRange", "/api/v1.0/SrvView.ReleaseIterator":
			return workflowViewRoute(t, w, call, []string{workflowAccountRow}, 2)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeResponse(t, w, `{"PxgRetVal":55}`)
		case "/api/v1.0/HostGroup.FindHosts":
			deviceFilters = append(deviceFilters, string(call.Body))
			writeResponse(t, w, `{"PxgRetVal":1,"strAccessor":"workflow-count-search"}`)
		case "/api/v1.0/ChunkAccessor.Release":
			writeResponse(t, w, `{}`)
		default:
			return false
		}
		return true
	})
	defer closeAdapterClient(t, c)
	limit := 1
	accounts, err := c.Devices().Accounts(context.Background(), adapter.AccountQuery{
		PageRequest: adapter.PageRequest{Limit: &limit}, Login: "j.doe", Domain: "SALES",
	})
	if err != nil || accounts.Total != 2 || accounts.Returned != 1 || !accounts.HasMore || accounts.NextOffset == nil || *accounts.NextOffset != 1 || accounts.Coverage != adapter.CoverageTruncated || len(accounts.Items) != 1 {
		t.Fatalf("account page=%+v err=%v", accounts, err)
	}
	account := accounts.Items[0]
	id, ok := c.VerifyResourceRef(account.Ref.String(), adapter.RefKindDeviceAccount)
	if !ok || id != "000102030405060708090a0b0c0d0e0f" || account.Login != "j.doe" || account.Principal != "j.doe@example.invalid" || account.Domain != "SALES" || account.Name != "J Doe" {
		t.Fatalf("account identity=%+v id=%q", account, id)
	}
	var accountRequest struct {
		View   string `json:"wstrViewName"`
		Filter string `json:"wstrFilter"`
	}
	if err := json.Unmarshal([]byte(accountFilter), &accountRequest); err != nil {
		t.Fatalf("decode account request: %v", err)
	}
	if accountRequest.View != "GlobalUsersListSrvViewName" {
		t.Errorf("account view=%q", accountRequest.View)
	}
	for _, token := range []string{`ul_wstrSamAccountName = "j.doe"`, `ul_wstrPrincipalName = "j.doe"`, `ul_wstrDomainSAM = "SALES"`} {
		if !strings.Contains(accountRequest.Filter, token) {
			t.Errorf("account lookup omitted %q: %s", token, accountRequest.Filter)
		}
	}
	encoded, err := json.Marshal(accounts)
	if err != nil || strings.Contains(string(encoded), "never-return") || strings.Contains(string(encoded), "workflow-view") {
		t.Fatalf("account page leaked private fields: %s (%v)", encoded, err)
	}

	for _, relation := range []string{"owner", "open_session"} {
		page, searchErr := c.Devices().Search(context.Background(), adapter.DeviceQuery{
			Group: group, User: &adapter.UserConstraint{Ref: account.Ref, Relation: relation}, CountOnly: true,
		})
		if searchErr != nil || page.Total == nil || *page.Total != 1 {
			t.Fatalf("%s search page=%+v err=%v", relation, page, searchErr)
		}
	}
	if len(deviceFilters) != 2 || !strings.Contains(deviceFilters[0], "KLHST_WKS_OWNER_ID = 0x000102030405060708090a0b0c0d0e0f") || !strings.Contains(deviceFilters[1], "KLHST_WKS_SESSION_USER_BINID = 0x000102030405060708090a0b0c0d0e0f") {
		t.Fatalf("owner and session constraints were conflated: %v", deviceFilters)
	}
	if _, err := c.Devices().Search(context.Background(), adapter.DeviceQuery{
		Group: group, User: &adapter.UserConstraint{Ref: account.Ref, Relation: "reported_session"}, CountOnly: true,
	}); !isWorkflowCode(err, adapter.ErrInvalidRequest) || len(deviceFilters) != 2 {
		t.Fatalf("invalid relation reached KSC: err=%v filters=%v", err, deviceFilters)
	}
	if count(peer.Calls(), "/api/v1.0/HostGroup.FindHosts") != 2 {
		t.Fatalf("owner/session searches made %d KSC calls", count(peer.Calls(), "/api/v1.0/HostGroup.FindHosts"))
	}
}

func TestWorkflowMoveInspectionPreservesRequestOrderAndCurrentIdentity(t *testing.T) {
	key, group, refs := workflowIdentity(t, []searchFixtureRow{
		searchRow("host-eligible", "agent-a", 55, 0),
		searchRow("host-already", "agent-b", 55, 0),
		searchRow("host-replaced", "agent-old", 55, 0),
	})
	var chunkRequest string
	authorize := func(_ context.Context, intent adapter.Intent) error {
		if intent.Operation == adapter.OpGetDevice && intent.ResolvedGroupID != nil && (intent.RequestedDevice == nil || len(intent.Fields) != 2) {
			return adapter.ErrPolicyDenied
		}
		return nil
	}
	c, peer := newWorkflowClient(t, key, authorize, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeResponse(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeResponse(t, w, `{"PxgRetVal":55}`)
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			writeResponse(t, w, `{"PxgRetVal":{"id":55,"parentId":-1,"name":"Unassigned","KLGRP_CHLDGRP_CNT":0,"KLGRP_CHLDHST_CNT":0}}`)
		case "/api/v1.0/HostGroup.FindHosts":
			writeResponse(t, w, `{"PxgRetVal":3,"strAccessor":"workflow-move-records"}`)
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			chunkRequest = string(call.Body)
			kscapitest.WriteChunk(t, w, []map[string]any{
				workflowHostRow("host-replaced", "agent-new", "Replaced", 20),
				workflowHostRow("host-already", "agent-b", "Already", 55),
				workflowHostRow("host-eligible", "agent-a", "Eligible", 10),
			})
		case "/api/v1.0/ChunkAccessor.Release":
			writeResponse(t, w, `{}`)
		default:
			return false
		}
		return true
	})
	defer closeAdapterClient(t, c)
	inspection, err := c.Devices().InspectMove(context.Background(), group, refs)
	if err != nil || inspection.Eligible != 1 || inspection.AlreadyInGroup != 1 || inspection.Unavailable != 1 || len(inspection.Targets) != 3 || len(inspection.ExpectedETags) != 2 || inspection.TargetETag == "" {
		t.Fatalf("move inspection=%+v err=%v", inspection, err)
	}
	wantStatus := []string{"eligible", "already_in_group", "unavailable"}
	for i, target := range inspection.Targets {
		if target.Ref != refs[i] || target.Status != wantStatus[i] {
			t.Errorf("target %d = %+v, want ref %s status %s", i, target, refs[i], wantStatus[i])
		}
		_, hasETag := inspection.ExpectedETags[refs[i].String()]
		if hasETag != (i < 2) {
			t.Errorf("target %d ETag presence=%t", i, hasETag)
		}
	}
	if inspection.Targets[1].Group == nil || *inspection.Targets[1].Group != group {
		t.Errorf("already satisfied target lost requested group: %+v", inspection.Targets[1])
	}
	if !strings.Contains(chunkRequest, `"nCount":3`) || count(peer.Calls(), "/api/v1.0/ChunkAccessor.Release") != 1 {
		t.Fatalf("selected records were not read and released as one bounded set: request=%s calls=%v", chunkRequest, peer.Calls())
	}
}

func TestWorkflowMoveInspectionRejectsUnavailableDestination(t *testing.T) {
	key, group, refs := workflowIdentity(t, []searchFixtureRow{
		searchRow("host-a", "agent-a", 55, 0),
	})
	var hostChecks int
	c, peer := newWorkflowClient(t, key, nil, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeResponse(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeResponse(t, w, `{"PxgRetVal":55}`)
		case "/api/v1.0/HostGroup.FindGroups":
			writeResponse(t, w, `{"PxgRetVal":1,"strAccessor":"children-before-delete"}`)
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			kscapitest.WriteChunk(t, w, []map[string]any{{"id": 72, "parentId": 55, "name": "Removed soon"}})
		case "/api/v1.0/ChunkAccessor.Release":
			writeResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.GetHostInfo":
			hostChecks++
			writeResponse(t, w, workflowHostInfo("host-a", "agent-a", 10))
		default:
			return false
		}
		return true
	})
	defer closeAdapterClient(t, c)
	children, err := c.Groups().Children(context.Background(), group)
	if err != nil || len(children.Items) != 1 {
		t.Fatalf("seed deleted child group ref: items=%d err=%v", len(children.Items), err)
	}
	inspection, err := c.Devices().InspectMove(context.Background(), children.Items[0].Ref, refs)
	if err == nil || inspection.Eligible != 0 {
		t.Fatalf("unavailable destination produced eligible inspection=%+v err=%v", inspection, err)
	}
	if hostChecks != 0 {
		t.Fatalf("unavailable destination reached %d device checks", hostChecks)
	}
	if count(peer.Calls(), "/api/v1.0/HostGroup.GetGroupInfoEx") != 1 {
		t.Fatalf("destination verification calls=%d, want one", count(peer.Calls(), "/api/v1.0/HostGroup.GetGroupInfoEx"))
	}
}
