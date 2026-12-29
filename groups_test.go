package kscapiadapter_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

func TestGroupsRootsSessionReuseDeterminismAndPolicy(t *testing.T) {
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch r.URL.Path {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "sess-1")
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeResponse(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeResponse(t, w, `{"PxgRetVal":1}`)
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			name := "Managed devices"
			body := string(call.Body)
			if strings.Contains(body, `"nGroupId":1`) {
				name = "Unassigned devices"
			}
			kscapitest.WriteGroupInfo(t, w, call, name)
		case "/api/v1.0/Session.EndSession":
			writeResponse(t, w, `{}`)
		default:
			http.NotFound(w, r)
		}
	})
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	var credentialCalls atomic.Int32
	newClient := func(auth adapter.Authorizer) *adapter.Client {
		t.Helper()
		c, err := adapter.NewClient(adapter.Config{
			Endpoint:         peer.Endpoint(),
			TargetGeneration: "gen-1",
			ReferenceKey:     key,
			RootCAs:          peer.CertPool(),
			Credentials: func(context.Context) (adapter.Credentials, error) {
				credentialCalls.Add(1)
				return adapter.PasswordCredentials("reader", "pw"), nil
			},
			Authorize: auth,
			Limits:    adapter.Limits{Timeout: 5 * time.Second, CleanupTimeout: time.Second},
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		return c
	}
	c := newClient(nil)
	defer func() {
		if err := c.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()
	ctx, trace := telemetry.Start(t.Context(), nil)
	first, err := c.Groups().Roots(ctx)
	if err != nil || len(first.Items) != 2 || first.Coverage != adapter.CoverageComplete || first.HasMore == nil || *first.HasMore {
		t.Fatalf("first Roots: %+v err=%v", first, err)
	}
	if trace.Queue != 0 {
		t.Errorf("uncontended client recorded %v of queue time", trace.Queue)
	}
	second, err := c.Groups().Roots(context.Background())
	if err != nil || first.Items[0].Ref.String() != second.Items[0].Ref.String() {
		t.Fatalf("second Roots mismatch: %+v vs %+v err=%v", first, second, err)
	}
	if first.Items[0].Role != adapter.RoleManaged || first.Items[0].DisplayName != "Managed devices" ||
		first.Items[1].Role != adapter.RoleUnassigned || first.Items[1].DisplayName != "Unassigned devices" ||
		first.Items[0].Origin != adapter.OriginStandalone || first.Items[1].Origin != adapter.OriginStandalone {
		t.Fatalf("unexpected roots: %+v", first.Items)
	}
	if got := count(peer.Calls(), "/Session.StartSession"); got != 1 {
		t.Errorf("StartSession count = %d, want 1", got)
	}
	if got := count(peer.Calls(), "/HostGroup.GetGroupInfoEx"); got != 4 {
		t.Errorf("GetGroupInfo count = %d, want 4", got)
	}
	if got := credentialCalls.Load(); got != 1 {
		t.Errorf("credential provider calls = %d, want 1 across two operations on one session", got)
	}
	callsBeforeDenied := len(peer.Calls())
	denied := newClient(func(context.Context, adapter.Intent) error { return errors.New("denied") })
	if _, err := denied.Groups().Roots(context.Background()); err == nil {
		t.Fatal("Roots with denied policy unexpectedly succeeded")
	}
	if err := denied.Close(context.Background()); err != nil {
		t.Errorf("close denied client: %v", err)
	}
	if got := len(peer.Calls()); got != callsBeforeDenied {
		t.Errorf("KSC calls after denied operation = %d, want unchanged at %d", got, callsBeforeDenied)
	}
	callsBeforeResolvedDenial := peer.Calls()
	resolvedDenied := newClient(func(_ context.Context, intent adapter.Intent) error {
		if intent.ResolvedGroupID != nil {
			return errors.New("resolved group denied")
		}
		return nil
	})
	if _, err := resolvedDenied.Groups().Roots(context.Background()); err == nil {
		t.Fatal("Roots with denied resolved group unexpectedly succeeded")
	} else {
		var apiErr *adapter.Error
		if !errors.As(err, &apiErr) || apiErr.Code != "not_found" {
			t.Fatalf("resolved denial error = %v, want not_found", err)
		}
	}
	if err := resolvedDenied.Close(context.Background()); err != nil {
		t.Errorf("close resolved-denied client: %v", err)
	}
	resolvedCalls := peer.Calls()[len(callsBeforeResolvedDenial):]
	if got := count(resolvedCalls, "/HostGroup.GetGroupInfoEx"); got != 0 {
		t.Errorf("GetGroupInfo calls after resolved denial = %d, want 0", got)
	}
}

func TestGroupsGetBothRootsBySignedReference(t *testing.T) {
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch r.URL.Path {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "sess-roots")
		case "/api/v1.0/Session.EndSession":
			writeResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeResponse(t, w, `{"PxgRetVal":20}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeResponse(t, w, `{"PxgRetVal":21}`)
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			body := string(call.Body)
			if strings.Contains(body, `"pArrAttributes":["id","name"]`) {
				name := "Managed devices"
				if strings.Contains(body, `"nGroupId":21`) {
					name = "Unassigned devices"
				}
				kscapitest.WriteGroupInfo(t, w, call, name)
				return
			}
			if strings.Contains(body, `"nGroupId":20`) {
				writeResponse(t, w, `{"PxgRetVal":{"id":20,"parentId":2,"name":"Managed devices","KLGRP_CHLDGRP_CNT":1,"KLGRP_CHLDHST_CNT":0}}`)
				return
			}
			if strings.Contains(body, `"nGroupId":21`) {
				writeResponse(t, w, `{"PxgRetVal":{"id":21,"name":"Unassigned devices","KLGRP_CHLDGRP_CNT":0,"KLGRP_CHLDHST_CNT":0}}`)
				return
			}
			writeResponse(t, w, `{"PxgRetVal":{"id":30,"parentId":20,"name":"Lab child","KLGRP_CHLDGRP_CNT":0,"KLGRP_CHLDHST_CNT":0}}`)
		case "/api/v1.0/HostGroup.FindGroups":
			if strings.Contains(string(call.Body), "(parentId = 20)") {
				writeResponse(t, w, `{"PxgRetVal":1,"strAccessor":"group-children"}`)
			} else {
				writeResponse(t, w, `{"PxgRetVal":0,"strAccessor":"group-empty"}`)
			}
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			writeResponse(t, w, `{"PxgRetVal":1,"pChunk":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"id":30,"parentId":20,"name":"Lab child","KLGRP_CHLDGRP_CNT":0,"KLGRP_CHLDHST_CNT":0}}]}}`)
		case "/api/v1.0/ChunkAccessor.Release":
			writeResponse(t, w, `{}`)
		default:
			http.NotFound(w, r)
		}
	})
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	var resolvedIDs []int
	client, err := adapter.NewClient(adapter.Config{
		Endpoint:         peer.Endpoint(),
		TargetGeneration: "gen-roots",
		ReferenceKey:     key,
		RootCAs:          peer.CertPool(),
		Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("reader", "pw"), nil
		},
		Authorize: func(_ context.Context, intent adapter.Intent) error {
			if intent.ResolvedGroupID != nil {
				resolvedIDs = append(resolvedIDs, *intent.ResolvedGroupID)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer func() {
		if err := client.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	roots, err := client.Groups().Roots(t.Context())
	if err != nil || len(roots.Items) != 2 {
		t.Fatalf("Roots = %+v, %v", roots, err)
	}
	rootViews := make(map[adapter.RootRole]adapter.GroupView, len(roots.Items))
	for _, root := range roots.Items {
		view, err := client.Groups().Get(t.Context(), root.Ref)
		if err != nil {
			t.Fatalf("Get root role %s: %v", root.Role, err)
		}
		if view.Ref != root.Ref || view.Name != root.DisplayName || view.ParentRef != nil {
			t.Errorf("Get root role %s = %+v; want same signed ref/name and no parent", root.Role, view)
		}
		if _, err := adapter.ParseStrongETag(view.ETag); err != nil {
			t.Errorf("root role %s ETag %q is not strong: %v", root.Role, view.ETag, err)
		}
		rootViews[root.Role] = view
	}
	managedChildren, err := client.Groups().Children(t.Context(), roots.Items[0].Ref)
	if err != nil || len(managedChildren.Items) != 1 || managedChildren.Items[0].ParentRef == nil || *managedChildren.Items[0].ParentRef != roots.Items[0].Ref {
		t.Fatalf("managed children = %+v, %v; want one child pointing to signed managed root", managedChildren, err)
	}
	unassignedChildren, err := client.Groups().Children(t.Context(), roots.Items[1].Ref)
	if err != nil || len(unassignedChildren.Items) != 0 || unassignedChildren.Coverage != adapter.CoverageComplete {
		t.Fatalf("unassigned children = %+v, %v; want an empty complete page", unassignedChildren, err)
	}
	child, err := client.Groups().Get(t.Context(), managedChildren.Items[0].Ref)
	if err != nil || child.Ref != managedChildren.Items[0].Ref || child.ParentRef == nil || *child.ParentRef != roots.Items[0].Ref {
		t.Fatalf("Get child = %+v, %v; want its signed root parent", child, err)
	}
	if !slices.Contains(resolvedIDs, 30) {
		t.Errorf("Get child did not authorize resolved native child ID: %v", resolvedIDs)
	}
	deniedClient, err := adapter.NewClient(adapter.Config{
		Endpoint:         peer.Endpoint(),
		TargetGeneration: "gen-roots",
		ReferenceKey:     key,
		RootCAs:          peer.CertPool(),
		Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("reader", "pw"), nil
		},
		Authorize: func(_ context.Context, intent adapter.Intent) error {
			if intent.ResolvedGroupID != nil && *intent.ResolvedGroupID == 30 {
				return errors.New("child access denied")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewClient denied child: %v", err)
	}
	callsBeforeDeniedChild := count(peer.Calls(), "/HostGroup.GetGroupInfoEx")
	if _, err := deniedClient.Groups().Get(t.Context(), child.Ref); err == nil {
		t.Fatal("denied child read unexpectedly succeeded")
	} else {
		var apiErr *adapter.Error
		if !errors.As(err, &apiErr) || apiErr.Code != adapter.ErrNotFound {
			t.Fatalf("denied child read error = %v, want not_found", err)
		}
	}
	if got := count(peer.Calls(), "/HostGroup.GetGroupInfoEx"); got != callsBeforeDeniedChild {
		t.Errorf("denied child read made %d detail calls, want none", got-callsBeforeDeniedChild)
	}
	if err := deniedClient.Close(context.Background()); err != nil {
		t.Errorf("Close denied child client: %v", err)
	}

	if _, err := adapter.ParseGroupRef("grp_c_1_0"); err == nil {
		t.Fatal("malformed child reference unexpectedly parsed")
	}
	unknownText := "grp_c_1_" + base64.RawURLEncoding.EncodeToString(append([]byte(`["999"]`), bytes.Repeat([]byte{1}, 32)...))
	unknown, err := adapter.ParseGroupRef(unknownText)
	if err != nil {
		t.Fatalf("ParseGroupRef unknown child: %v", err)
	}
	callsBeforeUnknown := len(peer.Calls())
	if _, err := client.Groups().Get(t.Context(), unknown); err == nil {
		t.Fatal("unknown child reference unexpectedly resolved")
	} else {
		var apiErr *adapter.Error
		if !errors.As(err, &apiErr) || apiErr.Code != adapter.ErrNotFound {
			t.Fatalf("unknown child error = %v, want not_found", err)
		}
	}
	if got := len(peer.Calls()); got != callsBeforeUnknown {
		t.Errorf("unknown child made %d KSC calls, want none", got-callsBeforeUnknown)
	}

	rootETag, err := adapter.ParseStrongETag(rootViews[adapter.RoleManaged].ETag)
	if err != nil {
		t.Fatalf("ParseStrongETag managed root: %v", err)
	}
	if _, err := client.Groups().Update(t.Context(), roots.Items[0].Ref, adapter.UpdateGroupInput{Name: "Renamed root"}, adapter.WriteOptions{IfMatch: rootETag}); err == nil {
		t.Fatal("Update root unexpectedly succeeded")
	} else {
		var apiErr *adapter.Error
		if !errors.As(err, &apiErr) || apiErr.Code != adapter.ErrConflict {
			t.Fatalf("Update root error = %v; want conflict", err)
		}
	}
	unassignedETag, err := adapter.ParseStrongETag(rootViews[adapter.RoleUnassigned].ETag)
	if err != nil {
		t.Fatalf("ParseStrongETag unassigned root: %v", err)
	}
	if _, err := client.Groups().Delete(t.Context(), roots.Items[1].Ref, adapter.WriteOptions{IfMatch: unassignedETag}); err == nil {
		t.Fatal("Delete root unexpectedly succeeded")
	} else {
		var apiErr *adapter.Error
		if !errors.As(err, &apiErr) || apiErr.Code != adapter.ErrConflict {
			t.Fatalf("Delete root error = %v; want conflict", err)
		}
	}
	if got := count(peer.Calls(), "/HostGroup.UpdateGroup") + count(peer.Calls(), "/HostGroup.RemoveGroup"); got != 0 {
		t.Errorf("root rename/delete made %d mutation calls, want none", got)
	}
}
