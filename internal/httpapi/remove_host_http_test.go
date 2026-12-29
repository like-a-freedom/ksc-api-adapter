package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestRemoveHostRejectsBodyIdentityMismatch(t *testing.T) {
	const generation = "gen-remove-host"
	key, err := adapter.NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	ref := makeSignedTestDeviceRef(t, key, generation, "device-guid-1", "agent-1")
	var removeCalls atomic.Int32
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
		case "/api/v1.0/HostGroup.RemoveHost":
			removeCalls.Add(1)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected native method %s", call.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration:  generation,
		AllowedImpacts:    []adapter.Impact{adapter.ImpactRead, adapter.ImpactDestructive},
		RequireIfMatchFor: []adapter.Impact{adapter.ImpactDestructive},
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
		Credentials:      func(context.Context) (adapter.Credentials, error) { return adapter.PasswordCredentials("u", "p"), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(context.Background()) })
	h, err := NewHandler(HandlerConfig{
		Client:      client,
		BearerToken: "test-token-value-123456",
		MaxInFlight: 1,
		MaxQueue:    1,
		Policy:      policy,
	})
	if err != nil {
		t.Fatal(err)
	}

	missingPrecondition := removeHostRequest(t, h, ref, "other-device", "")
	if missingPrecondition.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match status = %d, want 428", missingPrecondition.Code)
	}
	staleETag, err := adapter.DeviceFingerprintETag(12, "Old Device Name")
	if err != nil {
		t.Fatal(err)
	}
	stale := removeHostRequest(t, h, ref, "other-device", staleETag.HeaderValue())
	if stale.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale If-Match status = %d, want 412: %s", stale.Code, stale.Body.String())
	}
	etag, err := adapter.DeviceFingerprintETag(12, "Device One")
	if err != nil {
		t.Fatal(err)
	}
	got := removeHostRequest(t, h, ref, "other-device", etag.HeaderValue())
	if got.Code != http.StatusUnprocessableEntity && got.Code != http.StatusConflict {
		t.Fatalf("mismatched host identity status = %d, want 409 or 422: %s", got.Code, got.Body.String())
	}
	if calls := removeCalls.Load(); calls != 0 {
		t.Fatalf("HostGroup.RemoveHost called %d times for mismatched identity", calls)
	}
}

func removeHostRequest(t *testing.T, h *Handler, ref adapter.DeviceRef, hostName, ifMatch string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodDelete, "/v1/devices/"+ref.String()+"/host", strings.NewReader(`{"host_name":"`+hostName+`"}`))
	request.Header.Set("Authorization", "Bearer test-token-value-123456")
	request.Header.Set("Content-Type", "application/json")
	if ifMatch != "" {
		request.Header.Set("If-Match", ifMatch)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	return response
}
