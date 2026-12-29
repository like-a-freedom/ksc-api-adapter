package kscapiadapter_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

const workflowGeneration = "search-test-generation"

type workflowRoute func(http.ResponseWriter, *http.Request, kscapitest.Call) bool

func workflowKey(t *testing.T) adapter.ReferenceKey {
	t.Helper()
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x51}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	return key
}

func workflowIdentity(t *testing.T, rows []searchFixtureRow) (adapter.ReferenceKey, adapter.GroupRef, []adapter.DeviceRef) {
	t.Helper()
	key := workflowKey(t)
	fixtureRows := make([]searchFixtureRow, len(rows))
	copy(fixtureRows, rows)
	c, _, group := newSearchFixture(t, searchFixture{count: len(rows), rows: fixtureRows}, allowAllIntents, adapter.Limits{})
	defer closeAdapterClient(t, c)
	page, err := c.Devices().Search(context.Background(), adapter.DeviceQuery{
		Group: group, Fields: []adapter.DeviceField{adapter.DisplayName}, Limit: len(rows),
	})
	if err != nil || len(page.Items) != len(rows) {
		t.Fatalf("seed device refs: got %d items, err=%v", len(page.Items), err)
	}
	refs := make([]adapter.DeviceRef, 0, len(page.Items))
	for i, item := range page.Items {
		if item.Ref == nil {
			t.Fatalf("seed device %d has no signed reference", i)
		}
		refs = append(refs, *item.Ref)
	}
	return key, group, refs
}

func newWorkflowClient(t *testing.T, key adapter.ReferenceKey, authorize adapter.Authorizer, route workflowRoute) (*adapter.Client, *kscapitest.Peer) {
	t.Helper()
	if authorize == nil {
		authorize = allowAllIntents
	}
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch r.URL.Path {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "workflow-session")
		case "/api/v1.0/Session.EndSession":
			writeResponse(t, w, `{}`)
		default:
			if route != nil && route(w, r, call) {
				return
			}
			if call.Method == "/api/v1.0/Tasks.GetTaskGroup" {
				writeResponse(t, w, `{"PxgRetVal":55}`)
				return
			}
			http.NotFound(w, r)
		}
	})
	c, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: workflowGeneration, ReferenceKey: key,
		RootCAs: peer.CertPool(), ServiceMode: true, Authorize: authorize,
		Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("reader", "pw"), nil
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return c, peer
}

func workflowViewRoute(t *testing.T, w http.ResponseWriter, call kscapitest.Call, rows []string, total int) bool {
	t.Helper()
	switch call.Method {
	case "/api/v1.0/SrvView.ResetIterator":
		writeResponse(t, w, `{"wstrIteratorId":"workflow-view"}`)
	case "/api/v1.0/SrvView.GetRecordCount":
		writeResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d}`, total))
	case "/api/v1.0/SrvView.GetRecordRange":
		writeResponse(t, w, `{"pRecords":{"KLCSP_ITERATOR_ARRAY":[`+strings.Join(rows, ",")+`]}}`)
	case "/api/v1.0/SrvView.ReleaseIterator":
		writeResponse(t, w, `{}`)
	default:
		return false
	}
	return true
}

func workflowHostInfo(host, instance string, group int) string {
	return fmt.Sprintf(`{"PxgRetVal":{"KLHST_WKS_HOSTNAME":%q,"KLHST_INSTANCEID":%q,"KLHST_WKS_GROUPID":%d,"KLVSRV_ID":0,"KLHST_WKS_DN":"Desk"}}`, host, instance, group)
}

func workflowHostRow(host, instance, name string, group int) map[string]any {
	return map[string]any{
		"KLHST_WKS_HOSTNAME": host,
		"KLHST_INSTANCEID":   instance,
		"KLHST_WKS_DN":       name,
		"KLHST_WKS_GROUPID":  group,
		"KLVSRV_ID":          0,
	}
}
