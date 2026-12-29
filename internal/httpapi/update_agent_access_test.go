package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestUpdateAgentDisplayInfoRequiresCurrentSignedDeviceAccess(t *testing.T) {
	const generation = "update-agent-access-generation"
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x63}, 32))
	if err != nil {
		t.Fatal(err)
	}
	var denied, replaced atomic.Bool
	var hostInfoCalls, displayInfoCalls atomic.Int32
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "update-agent-access")
		case "/api/v1.0/Session.EndSession", "/api/v1.0/ChunkAccessor.Release":
			writeHTTPResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.GetHostInfo":
			hostInfoCalls.Add(1)
			instance := "agent-a"
			if replaced.Load() {
				instance = "agent-b"
			}
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"host-a","KLHST_INSTANCEID":"`+instance+`","KLHST_WKS_GROUPID":7,"KLVSRV_ID":0,"KLHST_WKS_DN":"Desk"}}`)
		case "/api/v1.0/UaControl.GetUpdateAgentsDisplayInfoForHost":
			displayInfoCalls.Add(1)
			writeHTTPResponse(t, w, `{"pUaInfo":[`+samplePoint+`]}`)
		default:
			t.Errorf("unexpected KSC call %s", call.Method)
			http.NotFound(w, nil)
		}
	})
	client, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: generation, ReferenceKey: key,
		RootCAs: peer.CertPool(), Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("reader", passwordCanary), nil
		},
		Authorize: func(_ context.Context, intent adapter.Intent) error {
			if denied.Load() && intent.Operation == adapter.OpUaControlGetUpdateAgentsDisplayInfoForHost && intent.ResolvedGroupID != nil && *intent.ResolvedGroupID == 7 {
				return adapter.ErrPolicyDenied
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeHTTPTestClient(t, client) })
	h, err := NewHandler(HandlerConfig{Client: client, BearerToken: bearerCanary, MaxInFlight: 2, MaxQueue: 2, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	ref := makeSignedTestDeviceRef(t, key, generation, "host-a", "agent-a")
	url := "/v1/update-agents/host/" + ref.String() + "/display-info"

	if response := perform(h, http.MethodGet, url, bearerCanary); response.Code != http.StatusOK {
		t.Fatalf("allowed signed device access HTTP %d: %s", response.Code, response.Body.String())
	}
	if hostInfoCalls.Load() != 1 || displayInfoCalls.Load() != 1 {
		t.Fatalf("allowed read calls: HostInfo=%d display=%d", hostInfoCalls.Load(), displayInfoCalls.Load())
	}

	if response := perform(h, http.MethodGet, "/v1/update-agents/host/host-a/display-info", bearerCanary); response.Code != http.StatusNotFound {
		t.Fatalf("raw host ID HTTP %d: %s", response.Code, response.Body.String())
	}
	if hostInfoCalls.Load() != 1 || displayInfoCalls.Load() != 1 {
		t.Fatalf("raw host ID reached KSC: HostInfo=%d display=%d", hostInfoCalls.Load(), displayInfoCalls.Load())
	}

	denied.Store(true)
	if response := perform(h, http.MethodGet, url, bearerCanary); response.Code < http.StatusBadRequest || response.Code >= http.StatusInternalServerError {
		t.Fatalf("revoked group access HTTP %d: %s", response.Code, response.Body.String())
	}
	if displayInfoCalls.Load() != 1 {
		t.Fatalf("revoked group access reached display-info: %d calls", displayInfoCalls.Load())
	}

	denied.Store(false)
	replaced.Store(true)
	if response := perform(h, http.MethodGet, url, bearerCanary); response.Code != http.StatusNotFound {
		t.Fatalf("replaced device instance HTTP %d: %s", response.Code, response.Body.String())
	}
	if displayInfoCalls.Load() != 1 {
		t.Fatalf("replaced instance reached display-info: %d calls", displayInfoCalls.Load())
	}
}
