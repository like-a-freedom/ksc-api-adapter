package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestDeviceTagHTTPReadPreviewAndConditionalSet(t *testing.T) {
	const generation = "gen-device-tags-http"
	key, err := adapter.NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	ref := makeSignedTestDeviceRef(t, key, generation, "device-guid-1", "agent-1")
	var mu sync.Mutex
	tags := []string{"manual-a"}
	setCalls := 0
	var setBody []byte
	peer := ktest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			ktest.WriteSession(t, w, "session-1")
		case "/api/v1.0/Session.EndSession":
			_, _ = w.Write([]byte(`{}`))
		case "/api/v1.0/HostGroup.GetHostInfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"PxgRetVal": map[string]any{
				"KLHST_WKS_HOSTNAME": "device-guid-1",
				"KLHST_INSTANCEID":   "agent-1",
				"KLHST_WKS_GROUPID":  12,
				"KLVSRV_ID":          0,
				"KLHST_WKS_DN":       "Device One",
			}})
		case "/api/v1.0/HostTagsApi.GetHostTags":
			mu.Lock()
			items := make([]map[string]any, 0, len(tags))
			for _, tag := range tags {
				items = append(items, map[string]any{"type": "params", "value": map[string]any{"KLHST_TagValue": tag}})
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"PxgRetVal": items})
		case "/api/v1.0/HostsTags.ListTags.GetAllTags":
			_ = json.NewEncoder(w).Encode(map[string]any{"PxgRetVal": []string{"manual-a", "manual-b"}})
		case "/api/v1.0/HostsTags.ListTags.SetTags":
			var request struct {
				Items []struct {
					Value struct {
						Tags []struct {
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
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode SetTags request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if request.Params.FullReplace || len(request.Items) != 1 || len(request.Items[0].Value.Tags) != 1 {
				t.Errorf("SetTags was not a single-item delta: %s", call.Body)
			}
			mu.Lock()
			setCalls++
			setBody = append([]byte(nil), call.Body...)
			for _, item := range request.Items {
				for _, change := range item.Value.Tags {
					if change.Value.Set {
						tags = append(tags, change.Value.Name)
					} else {
						for i := range tags {
							if tags[i] == change.Value.Name {
								tags = append(tags[:i], tags[i+1:]...)
								break
							}
						}
					}
				}
			}
			mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected native method %s", call.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration:  generation,
		AllowedImpacts:    []adapter.Impact{adapter.ImpactRead, adapter.ImpactUpdate},
		RequireIfMatchFor: []adapter.Impact{adapter.ImpactUpdate},
	})
	if err != nil {
		t.Fatal(err)
	}
	client, err := adapter.NewClient(adapter.Config{
		Endpoint:         peer.Endpoint(),
		TargetGeneration: generation,
		ReferenceKey:     key,
		RootCAs:          peer.CertPool(),
		Authorize:        policy.Authorize,
		CapabilityPolicy: policy,
		Credentials:      func(context.Context) (adapter.Credentials, error) { return adapter.PasswordCredentials("u", "p"), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(context.Background()) })
	var audits []adapter.AuditEvent
	h, err := NewHandler(HandlerConfig{
		Client:      client,
		BearerToken: "test-token-value-123456",
		MaxInFlight: 1,
		MaxQueue:    1,
		Policy:      policy,
		AuditSink: func(_ context.Context, event adapter.AuditEvent) error {
			audits = append(audits, event)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	get := closureReq(t, h, http.MethodGet, "/v1/devices/"+ref.String()+"/tags", nil)
	if get.Code != http.StatusOK || get.Header().Get("ETag") == "" {
		t.Fatalf("GET device tags = %d, ETag=%q body=%s", get.Code, get.Header().Get("ETag"), get.Body.String())
	}
	initialETag := get.Header().Get("ETag")

	preview := closureReq(t, h, http.MethodPatch, "/v1/devices/"+ref.String()+"/tags/preview", map[string]any{"tag": "manual-b", "present": true})
	if preview.Code != http.StatusOK || preview.Header().Get("ETag") != initialETag {
		t.Fatalf("preview device tag = %d, ETag=%q body=%s", preview.Code, preview.Header().Get("ETag"), preview.Body.String())
	}
	mu.Lock()
	if setCalls != 0 {
		t.Fatalf("preview made %d SetTags calls", setCalls)
	}
	mu.Unlock()

	missingPrecondition := closureReq(t, h, http.MethodPatch, "/v1/devices/"+ref.String()+"/tags", map[string]any{"tag": "manual-b", "present": true})
	if missingPrecondition.Code != http.StatusPreconditionRequired {
		t.Fatalf("PATCH without If-Match = %d, want 428 (%s)", missingPrecondition.Code, missingPrecondition.Body.String())
	}

	stale, err := adapter.DeviceFingerprintETag(13, "Other")
	if err != nil {
		t.Fatal(err)
	}
	staleRequest := httptest.NewRequest(http.MethodPatch, "/v1/devices/"+ref.String()+"/tags", strings.NewReader(`{"tag":"manual-b","present":true}`))
	staleRequest.Header.Set("Authorization", "Bearer test-token-value-123456")
	staleRequest.Header.Set("Content-Type", "application/json")
	staleRequest.Header.Set("If-Match", stale.HeaderValue())
	staleResponse := httptest.NewRecorder()
	h.ServeHTTP(staleResponse, staleRequest)
	if staleResponse.Code != http.StatusPreconditionFailed {
		t.Fatalf("PATCH with stale If-Match = %d, want 412 (%s)", staleResponse.Code, staleResponse.Body.String())
	}

	request := httptest.NewRequest(http.MethodPatch, "/v1/devices/"+ref.String()+"/tags", strings.NewReader(`{"tag":"manual-b","present":true}`))
	request.Header.Set("Authorization", "Bearer test-token-value-123456")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("If-Match", initialETag)
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("ETag") == "" || response.Header().Get("ETag") == initialETag {
		t.Fatalf("PATCH device tag = %d, ETag=%q body=%s", response.Code, response.Header().Get("ETag"), response.Body.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if setCalls != 1 || len(setBody) == 0 || len(tags) != 2 || tags[0] != "manual-a" || tags[1] != "manual-b" {
		t.Fatalf("SetTags calls=%d tags=%+v body=%s", setCalls, tags, setBody)
	}
	if len(audits) != 3 {
		t.Fatalf("write audit count = %d, want rejected precondition, stale precondition and success", len(audits))
	}
	success := audits[len(audits)-1]
	if success.OperationID != adapter.OpSetDeviceTag || len(success.TargetRefs) != 1 || success.TargetRefs[0] != ref.String() {
		t.Fatalf("successful write audit = %+v, want one verified device target", success)
	}
}
