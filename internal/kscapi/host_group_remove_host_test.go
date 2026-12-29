package kscapi

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestRemoveHostUsesDocumentedHostNameField(t *testing.T) {
	var calls atomic.Int32
	client, _ := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "session-1"),
		"Session.EndSession": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeRPCJSON(w, map[string]any{})
		},
		"HostGroup.RemoveHost": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			calls.Add(1)
			var body map[string]json.RawMessage
			if err := json.Unmarshal(call.Body, &body); err != nil {
				t.Fatalf("decode RemoveHost request: %v", err)
			}
			var got string
			if err := json.Unmarshal(body["strHostName"], &got); err != nil {
				t.Errorf("decode strHostName: %v", err)
			}
			if got != "device-guid-1" || len(body) != 1 {
				t.Errorf("RemoveHost request fields = %v, want only strHostName", body)
			}
			writeRPCJSON(w, map[string]any{})
		},
	}, time.Now)
	defer func() { _ = client.Close(context.Background()) }()

	if err := client.RemoveHost(context.Background(), &Budget{MaxRPCs: 20, MaxBytes: 2 << 20, ReserveRPCs: 2, ReserveBytes: 4096}, "device-guid-1"); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("RemoveHost calls = %d, want 1", got)
	}
}

func TestRemoveHostDoesNotReplayAfterSessionExpiry(t *testing.T) {
	var calls atomic.Int32
	client, _ := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "session-1"),
		"Session.EndSession": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeRPCJSON(w, map[string]any{})
		},
		"HostGroup.RemoveHost": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			calls.Add(1)
			w.Header().Set("WWW-Authenticate", `KSCBasic realm="KSC"`)
			w.WriteHeader(http.StatusUnauthorized)
		},
	}, time.Now)
	defer func() { _ = client.Close(context.Background()) }()

	if err := client.RemoveHost(context.Background(), &Budget{MaxRPCs: 20, MaxBytes: 2 << 20, ReserveRPCs: 2, ReserveBytes: 4096}, "device-guid-1"); err == nil {
		t.Fatal("expected session expiry error")
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("RemoveHost calls = %d, want no replay", got)
	}
}
