package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const workflowScope = "http-test-generation"

func administrationPeer(t *testing.T, override testOverride, ops ...string) (*Handler, *adapter.Client, *kscapitest.Peer, adapter.ReferenceKey) {
	t.Helper()
	peer := kscapitest.NewPeer(t)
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
			if err := json.Unmarshal(call.Body, &in); err != nil {
				t.Error(err)
			}
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"id":%d,"parentId":-1,"name":"Group %d","KLGRP_CHLDGRP_CNT":0,"KLGRP_CHLDHST_CNT":0}}`, in.ID, in.ID))
		default:
			http.NotFound(w, r)
		}
	})
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration: workflowScope, AllowOperations: ops,
		RequireIfMatchFor: []adapter.Impact{adapter.ImpactUpdate, adapter.ImpactDestructive},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := adapter.NewClient(adapter.Config{Endpoint: peer.Endpoint(), TargetGeneration: workflowScope, ReferenceKey: key, RootCAs: peer.CertPool(), Credentials: func(context.Context) (adapter.Credentials, error) {
		return adapter.PasswordCredentials("http-test-user", passwordCanary), nil
	}, Authorize: policy.Authorize})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeHTTPTestClient(t, c) })
	h, err := NewHandler(HandlerConfig{Client: c, BearerToken: bearerCanary, MaxInFlight: 4, MaxQueue: 4, Policy: policy, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return h, c, peer, key
}

func jsonBody(t *testing.T, data any) string {
	t.Helper()
	b, e := json.Marshal(data)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

type moveLab struct {
	h              *Handler
	peer           *kscapitest.Peer
	key            adapter.ReferenceKey
	group          string
	unassigned     string
	refs           []string
	moved, changed atomic.Bool
}

func movePeer(t *testing.T) *moveLab {
	t.Helper()
	lab := &moveLab{}
	var selected atomic.Int32
	h, c, peer, key := administrationPeer(t, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/HostGroup.FindHosts":
			n := strings.Count(string(call.Body), "host-")
			if n != 24 && n != 21 && n != 2 {
				t.Errorf("unscoped host filter count %d", n)
			}
			selected.Store(int32(n))
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"strAccessor":"targets"}`, n))
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			var req struct {
				Start int `json:"nStart"`
				Count int `json:"nCount"`
			}
			if e := json.Unmarshal(call.Body, &req); e != nil {
				t.Error(e)
			}
			rows := make([]map[string]any, 0, req.Count)
			for i := req.Start; i < req.Start+req.Count; i++ {
				index := int(selected.Load()) - i
				group := 11
				if index > 21 || lab.moved.Load() {
					group = 0
				}
				inst := "agent"
				if index == 24 {
					inst = "reinstalled"
				}
				display := "PC"
				if index == 3 && lab.changed.Load() {
					display = "Renamed"
				}
				rows = append(rows, map[string]any{"KLHST_WKS_HOSTNAME": fmt.Sprintf("host-%02d", index), "KLHST_INSTANCEID": inst, "KLHST_WKS_DN": display, "KLHST_WKS_GROUPID": group, "KLVSRV_ID": 0})
			}
			kscapitest.WriteChunk(t, w, rows)
		case "/api/v1.0/HostGroup.GetHostInfo":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"host-01","KLHST_INSTANCEID":"agent","KLHST_WKS_GROUPID":11,"KLVSRV_ID":0,"KLHST_WKS_DN":"PC"}}`)
		case "/api/v1.0/HostGroup.MoveHostsToGroup":
			if strings.Count(string(call.Body), "host-") != 21 || strings.Contains(string(call.Body), "host-22") {
				t.Error("wrong move scope")
			}
			lab.moved.Store(true)
			writeHTTPResponse(t, w, `{}`)
		case "/api/v1.0/UaControl.GetAssignUasAutomatically":
			writeHTTPResponse(t, w, `{"PxgRetVal":false}`)
		default:
			return false
		}
		return true
	}, "devices.move")
	roots, err := c.Groups().Roots(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	lab.h = h
	lab.peer = peer
	lab.key = key
	lab.group = roots.Items[0].Ref.String()
	lab.unassigned = roots.Items[1].Ref.String()
	for i := 1; i <= 24; i++ {
		lab.refs = append(lab.refs, makeSignedTestDeviceRef(t, key, workflowScope, fmt.Sprintf("host-%02d", i), "agent").String())
	}
	return lab
}

func TestAdministrationMovePreviewUsesOneRPCBudget(t *testing.T) {
	lab := movePeer(t)
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration: workflowScope, AllowOperations: []string{"devices.move"},
		RequireIfMatchFor: []adapter.Impact{adapter.ImpactUpdate, adapter.ImpactDestructive},
	})
	if err != nil {
		t.Fatal(err)
	}
	client, err := adapter.NewClient(adapter.Config{
		Endpoint: lab.peer.Endpoint(), TargetGeneration: workflowScope, ReferenceKey: lab.key, ServiceMode: true,
		RootCAs: lab.peer.CertPool(), Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("http-test-user", passwordCanary), nil
		},
		CapabilityPolicy: policy, Authorize: policy.Authorize,
		Limits: adapter.Limits{MaxRPCs: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Delivery().UpdateAgentsAutoAssign(t.Context()); err != nil {
		t.Fatalf("warm limited client session: %v", err)
	}
	t.Cleanup(func() { closeHTTPTestClient(t, client) })
	lab.h, err = NewHandler(HandlerConfig{
		Client: client, BearerToken: bearerCanary, MaxInFlight: 4, MaxQueue: 4,
		Policy: policy, Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	before := len(lab.peer.Calls())
	body := moveDevicesBody{TargetGroupRef: lab.group, DeviceRefs: lab.refs[:1]}
	w := workflowRequest(lab.h, http.MethodPost, "/v1/devices/move/preview", jsonBody(t, body))
	calls := lab.peer.Calls()[before:]
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), `"budget_exceeded"`) {
		t.Fatalf("move preview under MaxRPCs=3 HTTP %d after %d KSC calls: %s", w.Code, len(calls), w.Body.String())
	}
	if len(calls) > 3 {
		t.Fatalf("move preview used %d KSC calls under MaxRPCs=3: %+v", len(calls), calls)
	}
}

func TestAdministrationPreviewMoveToUnassignedRoot(t *testing.T) {
	lab := movePeer(t)
	groupResponse := workflowRequest(lab.h, http.MethodGet, "/v1/groups/"+lab.unassigned, "")
	var group struct {
		Ref       string `json:"ref"`
		ParentRef string `json:"parent_ref"`
		ETag      string `json:"etag"`
	}
	if groupResponse.Code != http.StatusOK || json.Unmarshal(groupResponse.Body.Bytes(), &group) != nil || group.Ref != lab.unassigned || group.ParentRef != "" {
		t.Fatalf("unassigned group GET HTTP %d: %s", groupResponse.Code, groupResponse.Body.String())
	}
	if _, err := adapter.ParseStrongETag(group.ETag); err != nil {
		t.Fatalf("unassigned group ETag %q: %v", group.ETag, err)
	}
	input := moveDevicesBody{TargetGroupRef: lab.unassigned, DeviceRefs: lab.refs[:2]}
	w := workflowRequest(lab.h, "POST", "/v1/devices/move/preview", jsonBody(t, input))
	var preview struct {
		ETag     string          `json:"etag"`
		Affected int             `json:"affected_count"`
		Proposed json.RawMessage `json:"proposed"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &preview) != nil || preview.Affected != 2 || preview.ETag == "" || len(preview.Proposed) == 0 {
		t.Fatalf("unassigned move preview HTTP %d: %s", w.Code, w.Body.String())
	}
	if lab.moved.Load() {
		t.Fatal("move preview mutated KSC")
	}
}

func TestAdministrationPreviewMove(t *testing.T) {
	lab := movePeer(t)
	inspect := func(n int) string {
		findBefore := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/HostGroup.FindHosts")
		chunkBefore := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/ChunkAccessor.GetItemsChunk")
		releaseBefore := countHTTPCalls(lab.peer.Calls(), "/api/v1.0/ChunkAccessor.Release")
		input := moveDevicesBody{TargetGroupRef: lab.group, DeviceRefs: lab.refs[:n]}
		w := workflowRequest(lab.h, "POST", "/v1/devices/move/preview", jsonBody(t, input))
		if countHTTPCalls(lab.peer.Calls(), "/api/v1.0/HostGroup.FindHosts") != findBefore+1 ||
			countHTTPCalls(lab.peer.Calls(), "/api/v1.0/ChunkAccessor.GetItemsChunk") != chunkBefore+1 ||
			countHTTPCalls(lab.peer.Calls(), "/api/v1.0/ChunkAccessor.Release") != releaseBefore+1 {
			t.Fatalf("inspection of %d devices did not use one bounded host batch", n)
		}
		var preview struct {
			ETag     string
			Affected int `json:"affected_count"`
			Current  struct {
				Targets []struct {
					Status, Ref string
					Group       string `json:"group_ref"`
				}
				ETags map[string]string `json:"expected_etags"`
			}
			Proposed json.RawMessage
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &preview) != nil || len(preview.Current.Targets) != n || preview.Affected != 21 || preview.ETag == "" {
			t.Fatalf("move preview HTTP %d, want %d inspected and 21 eligible", w.Code, n)
		}
		for i, item := range preview.Current.Targets {
			state := "eligible"
			if i >= 21 {
				state = "already_in_group"
			}
			if i == 23 {
				state = "unavailable"
			}
			if item.Ref != lab.refs[i] || item.Status != state || (item.Group == "") != (state == "unavailable") {
				t.Errorf("item %d status %s", i, item.Status)
			}
		}
		if n == 24 && len(preview.Proposed) > 0 {
			t.Error("ambiguous request silently narrowed")
		}
		return string(preview.Proposed)
	}
	inspect(24)
	ready := inspect(21)
	if lab.moved.Load() {
		t.Fatal("preview mutated KSC")
	}
	var draft map[string]any
	if json.Unmarshal([]byte(ready), &draft) != nil || draft["expected_target_etag"] == nil || draft["expected_etags"] == nil {
		t.Fatal("preview did not supply both preconditions")
	}
	old := draft["expected_target_etag"]
	wrong, err := adapter.GroupFingerprintETag(0, "Renamed")
	if err != nil {
		t.Fatal(err)
	}
	draft["expected_target_etag"] = wrong.HeaderValue()
	if w := workflowRequest(lab.h, "POST", "/v1/devices/move", jsonBody(t, draft)); w.Code != 412 || lab.moved.Load() {
		t.Errorf("target change reached execution, HTTP %d", w.Code)
	}
	draft["expected_target_etag"] = old
	lab.changed.Store(true)
	if w := workflowRequest(lab.h, "POST", "/v1/devices/move", jsonBody(t, draft)); w.Code != 412 || lab.moved.Load() {
		t.Errorf("changed device reached execution, HTTP %d", w.Code)
	}
	lab.changed.Store(false)
	w := workflowRequest(lab.h, "POST", "/v1/devices/move", ready)
	if w.Code != 200 || !lab.moved.Load() || !strings.Contains(w.Body.String(), `"succeeded":21`) {
		t.Fatalf("move 21 HTTP %d", w.Code)
	}
	if countHTTPCalls(lab.peer.Calls(), "/api/v1.0/HostGroup.MoveHostsToGroup") != 1 {
		t.Error("expected a single move")
	}
}
