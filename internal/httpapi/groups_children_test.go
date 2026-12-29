package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

type groupChildrenHTTPPage struct {
	Items []struct {
		Name string `json:"name"`
	} `json:"items"`
	Offset     int    `json:"offset"`
	NextOffset *int   `json:"next_offset"`
	HasMore    *bool  `json:"has_more"`
	Coverage   string `json:"coverage"`
}

func newGroupChildrenHTTPHandler(t *testing.T, total int, maxRows int, authorizers ...adapter.Authorizer) (*Handler, *adapter.Client, *kscapitest.Peer) {
	t.Helper()
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "groups-http-session")
		case "/api/v1.0/Session.EndSession", "/api/v1.0/ChunkAccessor.Release":
			writeHTTPResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeHTTPResponse(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeHTTPResponse(t, w, `{"PxgRetVal":1}`)
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			var request struct {
				ID int `json:"nGroupId"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode group details request: %v", err)
				return
			}
			name := "Managed devices"
			if request.ID == 1 {
				name = "Unassigned devices"
			}
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":{"id":%d,"name":%q}}`, request.ID, name))
		case "/api/v1.0/HostGroup.FindGroups":
			writeHTTPResponse(t, w, fmt.Sprintf(`{"PxgRetVal":%d,"strAccessor":"children"}`, total))
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			var request struct {
				Start int `json:"nStart"`
				Count int `json:"nCount"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode child chunk request: %v", err)
				return
			}
			end := min(total, request.Start+request.Count)
			rows := make([]map[string]any, 0, max(0, end-request.Start))
			for index := request.Start; index < end; index++ {
				rows = append(rows, map[string]any{
					"type": "params",
					"value": map[string]any{
						"id":                2001 + index,
						"parentId":          0,
						"name":              fmt.Sprintf("Operations branch %03d", index+1),
						"KLGRP_CHLDGRP_CNT": 0,
						"KLGRP_CHLDHST_CNT": 0,
					},
				})
			}
			body, err := json.Marshal(map[string]any{
				"PxgRetVal": len(rows),
				"pChunk":    map[string]any{"KLCSP_ITERATOR_ARRAY": rows},
			})
			if err != nil {
				t.Errorf("encode child chunk: %v", err)
				return
			}
			if _, err := w.Write(body); err != nil {
				t.Errorf("write child chunk: %v", err)
			}
		default:
			t.Errorf("unexpected KSC method %q", call.Method)
		}
	})
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	var authorize adapter.Authorizer
	if len(authorizers) > 0 {
		authorize = authorizers[0]
	}
	client, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "groups-http-generation", ReferenceKey: key,
		RootCAs: peer.CertPool(), Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("http-reader", "http-password-private"), nil
		}, Authorize: authorize,
		Limits: adapter.Limits{Timeout: 5 * time.Second, CleanupTimeout: time.Second, MaxRows: maxRows},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	h := newHTTPTestHandler(t, client, nil, 2, 2)
	return h, client, peer
}

func TestGroupChildrenHTTPWindowFor101Groups(t *testing.T) {
	h, client, peer := newGroupChildrenHTTPHandler(t, 101, 200)
	defer closeHTTPTestClient(t, client)
	roots, err := client.Groups().Roots(t.Context())
	if err != nil {
		t.Fatalf("Roots: %v", err)
	}
	legacy, err := client.Groups().Children(t.Context(), roots.Items[0].Ref)
	if err != nil || len(legacy.Items) != 100 || legacy.NextOffset == nil || *legacy.NextOffset != 100 {
		t.Fatalf("legacy Children first page = %+v, err=%v", legacy, err)
	}
	path := "/v1/groups/" + roots.Items[0].Ref.String() + "/children"
	firstResponse := perform(h, http.MethodGet, path, bearerCanary)
	if firstResponse.Code != http.StatusOK {
		t.Fatalf("first page HTTP %d: %s", firstResponse.Code, firstResponse.Body.String())
	}
	var first groupChildrenHTTPPage
	if err := json.Unmarshal(firstResponse.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode first page: %v", err)
	}
	if first.Offset != 0 || len(first.Items) != 100 || first.Items[0].Name != "Operations branch 001" || first.Items[99].Name != "Operations branch 100" || first.NextOffset == nil || *first.NextOffset != 100 || first.HasMore == nil || !*first.HasMore || first.Coverage != "truncated" {
		t.Fatalf("first page = %+v, want 100 with continuation at 100", first)
	}
	if json.Valid(firstResponse.Body.Bytes()) && containsJSONKey(t, firstResponse.Body.Bytes(), "total") {
		t.Fatal("group count must not be exposed in the public page")
	}
	secondResponse := perform(h, http.MethodGet, path+"?offset=100&limit=1", bearerCanary)
	if secondResponse.Code != http.StatusOK {
		t.Fatalf("second page HTTP %d: %s", secondResponse.Code, secondResponse.Body.String())
	}
	var second groupChildrenHTTPPage
	if err := json.Unmarshal(secondResponse.Body.Bytes(), &second); err != nil {
		t.Fatalf("decode second page: %v", err)
	}
	if second.Offset != 100 || len(second.Items) != 1 || second.Items[0].Name != "Operations branch 101" || second.NextOffset != nil || second.HasMore == nil || *second.HasMore || second.Coverage != "complete" {
		t.Fatalf("second page = %+v, want group 101 and complete coverage", second)
	}
	if got := countHTTPCalls(peer.Calls(), "/api/v1.0/ChunkAccessor.Release"); got != 3 {
		t.Fatalf("released accessors = %d, want one per Go or HTTP page", got)
	}
}

func TestGroupChildrenHTTPRejectsInvalidPageParametersBeforeKSC(t *testing.T) {
	h, client, peer := newGroupChildrenHTTPHandler(t, 101, 10)
	defer closeHTTPTestClient(t, client)
	roots, err := client.Groups().Roots(t.Context())
	if err != nil {
		t.Fatalf("Roots: %v", err)
	}
	path := "/v1/groups/" + roots.Items[0].Ref.String() + "/children"
	for _, query := range []string{
		"?limit=0",
		"?limit=11",
		"?limit=101",
		"?limit=-1",
		"?offset=-1",
		"?offset=100000",
		"?offset=bad",
		"?limit=2&limit=3",
		"?unknown=1",
		"?limit=",
	} {
		response := perform(h, http.MethodGet, path+query, bearerCanary)
		if response.Code != http.StatusUnprocessableEntity {
			t.Errorf("query %q returned HTTP %d, want 422", query, response.Code)
		}
	}
	if got := countHTTPCalls(peer.Calls(), "/api/v1.0/HostGroup.FindGroups"); got != 0 {
		t.Fatalf("invalid queries reached KSC %d times", got)
	}
	response := perform(h, http.MethodGet, path, bearerCanary)
	if response.Code != http.StatusOK {
		t.Fatalf("default page HTTP %d: %s", response.Code, response.Body.String())
	}
	var page groupChildrenHTTPPage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode default page: %v", err)
	}
	if len(page.Items) != 10 || page.NextOffset == nil || *page.NextOffset != 10 {
		t.Fatalf("default page returned %d rows with next=%v, want configured max_rows=10", len(page.Items), page.NextOffset)
	}
}

func TestGroupChildrenHTTPStopsAt100000WithoutNextOffset(t *testing.T) {
	h, client, _ := newGroupChildrenHTTPHandler(t, 100001, 100)
	defer closeHTTPTestClient(t, client)
	roots, err := client.Groups().Roots(t.Context())
	if err != nil {
		t.Fatalf("Roots: %v", err)
	}
	path := "/v1/groups/" + roots.Items[0].Ref.String() + "/children?offset=99999&limit=100"
	response := perform(h, http.MethodGet, path, bearerCanary)
	if response.Code != http.StatusOK {
		t.Fatalf("boundary page HTTP %d: %s", response.Code, response.Body.String())
	}
	var page groupChildrenHTTPPage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode boundary page: %v", err)
	}
	if page.Offset != 99999 || len(page.Items) != 1 || page.NextOffset != nil || page.HasMore == nil || !*page.HasMore || page.Coverage != "truncated" {
		t.Fatalf("boundary page = %+v, want final allowed item, has_more and no next_offset", page)
	}
}

func TestGroupChildrenHTTPChecksACLForRequestedPageBeforeReturningNames(t *testing.T) {
	var resolved []int
	h, client, peer := newGroupChildrenHTTPHandler(t, 101, 100, func(_ context.Context, intent adapter.Intent) error {
		if intent.Operation == adapter.OpListGroupChildren && intent.ResolvedGroupID != nil {
			resolved = append(resolved, *intent.ResolvedGroupID)
			if *intent.ResolvedGroupID == 2101 {
				return errors.New("group is unavailable")
			}
		}
		return nil
	})
	defer closeHTTPTestClient(t, client)
	roots, err := client.Groups().Roots(t.Context())
	if err != nil {
		t.Fatalf("Roots: %v", err)
	}
	path := "/v1/groups/" + roots.Items[0].Ref.String() + "/children?offset=100&limit=1"
	response := perform(h, http.MethodGet, path, bearerCanary)
	if response.Code != http.StatusNotFound || bytes.Contains(response.Body.Bytes(), []byte("Operations branch 101")) {
		t.Fatalf("denied page response = %d %s", response.Code, response.Body.String())
	}
	if len(resolved) != 2 || resolved[0] != 0 || resolved[1] != 2101 {
		t.Fatalf("ACL IDs = %v, want the parent and requested child on this page", resolved)
	}
	if got := countHTTPCalls(peer.Calls(), "/api/v1.0/ChunkAccessor.Release"); got != 1 {
		t.Fatalf("released accessors = %d, want one after denial", got)
	}
}

func containsJSONKey(t *testing.T, data []byte, key string) bool {
	t.Helper()
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatalf("decode response object: %v", err)
	}
	_, ok := object[key]
	return ok
}
