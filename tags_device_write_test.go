package kscapiadapter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

type deviceTagsFixture struct {
	mu           sync.Mutex
	instanceID   string
	vserverID    int
	tags         []kscapi.HostTag
	setCalls     []ktest.Call
	setStatus    int
	hostTagReads atomic.Int32
}

func newDeviceTagsClient(t *testing.T, fixture *deviceTagsFixture) (*Client, DeviceRef, *ktest.Peer) {
	t.Helper()
	const generation = "gen-device-tags"
	peer := ktest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			ktest.WriteSession(t, w, "session-1")
		case "/api/v1.0/Session.EndSession":
			_, _ = w.Write([]byte(`{}`))
		case "/api/v1.0/HostGroup.GetHostInfo":
			fixture.mu.Lock()
			instanceID, vserverID := fixture.instanceID, fixture.vserverID
			fixture.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"PxgRetVal": map[string]any{
				"KLHST_WKS_HOSTNAME": "device-guid-1",
				"KLHST_INSTANCEID":   instanceID,
				"KLHST_WKS_GROUPID":  12,
				"KLVSRV_ID":          vserverID,
				"KLHST_WKS_DN":       "Device One",
			}})
		case "/api/v1.0/HostTagsApi.GetHostTags":
			fixture.hostTagReads.Add(1)
			fixture.mu.Lock()
			items := make([]map[string]any, 0, len(fixture.tags))
			for _, tag := range fixture.tags {
				items = append(items, map[string]any{"type": "params", "value": map[string]any{
					"KLHST_TagValue":                  tag.Value,
					"KLHST_IS_TAG_SET_BY_PRODUCT":     tag.SetByProduct,
					"KLHST_IS_TAG_SET_BY_HOSTTAGRULE": tag.SetByRule,
				}})
			}
			fixture.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"PxgRetVal": items})
		case "/api/v1.0/HostsTags.ListTags.GetAllTags":
			_ = json.NewEncoder(w).Encode(map[string]any{"PxgRetVal": []string{"manual-a", "manual-b", "rule-tag"}})
		case "/api/v1.0/HostsTags.ListTags.SetTags":
			fixture.mu.Lock()
			fixture.setCalls = append(fixture.setCalls, call)
			setStatus := fixture.setStatus
			fixture.mu.Unlock()
			if setStatus != 0 {
				w.Header().Set("WWW-Authenticate", `KSCBasic realm="KSC"`)
				w.WriteHeader(setStatus)
				return
			}
			var request struct {
				Items []struct {
					Type  string `json:"type"`
					Value struct {
						Host string `json:"KLTAGS_ITEM_ID"`
						Tags []struct {
							Type  string `json:"type"`
							Value struct {
								Name string `json:"KLTAGS_VALUE"`
								Set  bool   `json:"KLTAGS_SET"`
							} `json:"value"`
						} `json:"KLTAGS_TAGS"`
					} `json:"value"`
				} `json:"pListItemsTags"`
				Params map[string]any `json:"pParams"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode SetTags request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fixture.mu.Lock()
			for _, item := range request.Items {
				for _, change := range item.Value.Tags {
					found := false
					for i := range fixture.tags {
						if fixture.tags[i].Value == change.Value.Name {
							found = true
							if !change.Value.Set {
								fixture.tags = append(fixture.tags[:i], fixture.tags[i+1:]...)
							}
							break
						}
					}
					if change.Value.Set && !found {
						fixture.tags = append(fixture.tags, kscapi.HostTag{Value: change.Value.Name})
					}
				}
			}
			fixture.mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected native method %s", call.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	policy, err := NewCapabilityPolicy(CapabilityPolicyConfig{
		TargetGeneration:  generation,
		AllowedImpacts:    []Impact{ImpactRead, ImpactUpdate},
		RequireIfMatchFor: []Impact{ImpactUpdate},
	})
	if err != nil {
		t.Fatal(err)
	}
	key, err := NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(Config{
		Endpoint:         peer.Endpoint(),
		TargetGeneration: generation,
		ReferenceKey:     key,
		RootCAs:          peer.CertPool(),
		Authorize:        policy.Authorize,
		CapabilityPolicy: policy,
		Credentials:      func(context.Context) (Credentials, error) { return PasswordCredentials("u", "p"), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(context.Background()) })
	ref, err := encodeDeviceRef(client.key, client.generation, "device-guid-1", "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	return client, ref, peer
}

func TestGetDeviceTagsRejectsDifferentAgentOrVirtualServer(t *testing.T) {
	for _, tc := range []struct {
		name       string
		instanceID string
		vserverID  int
	}{
		{name: "different agent instance", instanceID: "agent-2", vserverID: 0},
		{name: "virtual server device", instanceID: "agent-1", vserverID: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &deviceTagsFixture{instanceID: tc.instanceID, vserverID: tc.vserverID, tags: []kscapi.HostTag{{Value: "manual-a"}}}
			client, ref, _ := newDeviceTagsClient(t, fixture)
			if _, err := client.Tags().GetDeviceTags(context.Background(), ref); !hasDeviceTagError(err, ErrNotFound) {
				t.Fatalf("GetDeviceTags error = %v, want ErrNotFound", err)
			}
			if got := fixture.hostTagReads.Load(); got != 0 {
				t.Fatalf("HostTagsApi.GetHostTags calls = %d, want 0 for an unresolved device", got)
			}
		})
	}
}

func TestSetDeviceTagAddsAndRemovesOnlyOneExistingTag(t *testing.T) {
	fixture := &deviceTagsFixture{
		instanceID: "agent-1",
		tags:       []kscapi.HostTag{{Value: "manual-a"}},
	}
	client, ref, _ := newDeviceTagsClient(t, fixture)
	ctx := context.Background()
	initial, err := client.Tags().GetDeviceTagsState(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if initial.ETag == "" {
		t.Fatal("GetDeviceTagsState returned no ETag")
	}

	added, err := client.Tags().SetDeviceTag(ctx, ref, DeviceTagMutation{Tag: "manual-b", Present: true}, WriteOptions{IfMatch: mustParseETag(t, initial.ETag)})
	if err != nil {
		t.Fatalf("SetDeviceTag add: %v", err)
	}
	if added.Outcome != OutcomeSucceeded || added.Resource == nil || added.ETag == initial.ETag {
		t.Fatalf("add outcome = %+v, want verified new state", added)
	}
	if len(added.Resource.Items) != 2 || added.Resource.Items[0].Value != "manual-a" || added.Resource.Items[1].Value != "manual-b" {
		t.Fatalf("add changed unrelated tags: %+v", added.Resource.Items)
	}
	assertOneTagDelta(t, fixture.setCalls, "manual-b", true)

	stale := mustParseETag(t, initial.ETag)
	_, err = client.Tags().SetDeviceTag(ctx, ref, DeviceTagMutation{Tag: "manual-a", Present: true}, WriteOptions{IfMatch: stale})
	if !hasDeviceTagError(err, ErrPreconditionFailed) {
		t.Fatalf("stale SetDeviceTag error = %v, want ErrPreconditionFailed", err)
	}
	if got := len(fixture.setCalls); got != 1 {
		t.Fatalf("SetTags calls after stale ETag = %d, want 1", got)
	}

	removed, err := client.Tags().SetDeviceTag(ctx, ref, DeviceTagMutation{Tag: "manual-a", Present: false}, WriteOptions{IfMatch: mustParseETag(t, added.ETag)})
	if err != nil {
		t.Fatalf("SetDeviceTag remove: %v", err)
	}
	if removed.Resource == nil || len(removed.Resource.Items) != 1 || removed.Resource.Items[0].Value != "manual-b" {
		t.Fatalf("remove changed unrelated tags: %+v", removed.Resource)
	}
	assertOneTagDelta(t, fixture.setCalls[1:], "manual-a", false)
}

func TestSetDeviceTagRefusesAutomaticRemovalAndUnknownTag(t *testing.T) {
	fixture := &deviceTagsFixture{
		instanceID: "agent-1",
		tags:       []kscapi.HostTag{{Value: "rule-tag", SetByRule: true}},
	}
	client, ref, _ := newDeviceTagsClient(t, fixture)
	state, err := client.Tags().GetDeviceTagsState(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Tags().SetDeviceTag(context.Background(), ref, DeviceTagMutation{Tag: "rule-tag", Present: false}, WriteOptions{IfMatch: mustParseETag(t, state.ETag)}); !hasDeviceTagError(err, ErrConflict) {
		t.Fatalf("automatic tag removal error = %v, want ErrConflict", err)
	}
	if _, err := client.Tags().SetDeviceTag(context.Background(), ref, DeviceTagMutation{Tag: "unlisted", Present: true}, WriteOptions{IfMatch: mustParseETag(t, state.ETag)}); err == nil {
		t.Fatal("SetDeviceTag accepted an unknown tag")
	}
	if got := len(fixture.setCalls); got != 0 {
		t.Fatalf("SetTags calls = %d, want 0 for automatic or unknown tag", got)
	}
}

func TestSetDeviceTagDoesNotReplayAfterSessionExpiry(t *testing.T) {
	fixture := &deviceTagsFixture{
		instanceID: "agent-1",
		tags:       []kscapi.HostTag{{Value: "manual-a"}},
		setStatus:  http.StatusUnauthorized,
	}
	client, ref, _ := newDeviceTagsClient(t, fixture)
	state, err := client.Tags().GetDeviceTagsState(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Tags().SetDeviceTag(context.Background(), ref, DeviceTagMutation{Tag: "manual-b", Present: true}, WriteOptions{IfMatch: mustParseETag(t, state.ETag)})
	if err == nil {
		t.Fatal("SetDeviceTag succeeded after session expiry")
	}
	if got := len(fixture.setCalls); got != 1 {
		t.Fatalf("SetTags calls after session expiry = %d, want no replay", got)
	}
}

func assertOneTagDelta(t *testing.T, calls []ktest.Call, value string, set bool) {
	t.Helper()
	if len(calls) != 1 {
		t.Fatalf("SetTags call count = %d, want 1", len(calls))
	}
	var request struct {
		Items []struct {
			Type  string `json:"type"`
			Value struct {
				Host string `json:"KLTAGS_ITEM_ID"`
				Tags []struct {
					Type  string `json:"type"`
					Value struct {
						Name string `json:"KLTAGS_VALUE"`
						Set  bool   `json:"KLTAGS_SET"`
					} `json:"value"`
				} `json:"KLTAGS_TAGS"`
			} `json:"value"`
		} `json:"pListItemsTags"`
		Params struct {
			FullReplace bool `json:"KLTAGS_FULL_REPLACE"`
		} `json:"pParams"`
	}
	if err := json.Unmarshal(calls[0].Body, &request); err != nil {
		t.Fatalf("decode SetTags request: %v", err)
	}
	if request.Params.FullReplace || len(request.Items) != 1 || len(request.Items[0].Value.Tags) != 1 {
		t.Fatalf("SetTags request is not a single-item delta: %s", calls[0].Body)
	}
	change := request.Items[0].Value.Tags[0]
	if request.Items[0].Value.Host != "device-guid-1" || change.Value.Name != value || change.Value.Set != set {
		t.Fatalf("SetTags request targeted unexpected delta: %s", calls[0].Body)
	}
}

func hasDeviceTagError(err error, code ErrorCode) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.Code == code
}

func mustParseETag(t *testing.T, raw string) ETag {
	t.Helper()
	etag, err := ParseStrongETag(raw)
	if err != nil {
		t.Fatalf("ParseStrongETag(%q): %v", raw, err)
	}
	return etag
}
