package kscapi

import (
	"context"
	json "encoding/json/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestDecodePolicyProfileEnumParamsMap(t *testing.T) {
	raw := []byte(`{"branch":{"type":"params","value":{"KLSSPOL_PRF_ENABLED":{"type":"params","value":{"KLPRSS_Val":true}},"KLSSPOL_PRF_PROTECTED":{"type":"params","value":{"KLPRSS_Val":false}},"EXPRESSION":null}}}`)
	entries, err := DecodeProfileEnum(raw)
	if err != nil {
		t.Fatalf("DecodeProfileEnum: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "branch" {
		t.Fatalf("entries = %#v, want one branch profile", entries)
	}
	attrs := entries[0].Attrs
	if !attrs.HasEnabled || !attrs.Enabled || !attrs.HasProtected || attrs.Protected {
		t.Fatalf("profile flags = %+v, want enabled and unprotected", attrs)
	}
	if string(attrs.Expression) != "null" {
		t.Fatalf("expression = %s, want null", attrs.Expression)
	}
}

func TestReadNetworkAgentTaskCompletionPeriodSameSessionAndCleanup(t *testing.T) {
	var releaseCount int
	client, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "sess-policy-settings"),
		"Policy.GetPolicyData": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			if call.Session != "sess-policy-settings" {
				t.Errorf("GetPolicyData session = %q", call.Session)
			}
			_, _ = w.Write([]byte(`{"PxgRetVal":{"type":"params","value":{"KLPOL_ID":1,"KLPOL_PRODUCT":"1103","KLPOL_VERSION":"1.0.0.0"}}}`))
		},
		"Policy.GetPolicyContents": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			if call.Session != "sess-policy-settings" {
				t.Errorf("GetPolicyContents session = %q", call.Session)
			}
			_, _ = w.Write([]byte(`{"PxgRetVal":"native-settings-handle"}`))
		},
		"SsContents.SS_GetNames": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			if call.Session != "sess-policy-settings" {
				t.Errorf("SS_GetNames session = %q", call.Session)
			}
			_, _ = w.Write([]byte(`{"PxgRetVal":["86"]}`))
		},
		"SsContents.Ss_Read": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			if call.Session != "sess-policy-settings" {
				t.Errorf("Ss_Read session = %q", call.Session)
			}
			_, _ = w.Write([]byte(`{"PxgRetVal":{"type":"params","value":{"KLEVP_NF_EVENTS_TO_SERVER_PERIOD":{"type":"params","value":{"KLPRSS_Val":15}}}}}`))
		},
		"SsContents.Ss_Release": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			releaseCount++
			if call.Session != "sess-policy-settings" {
				t.Errorf("Ss_Release session = %q", call.Session)
			}
			_, _ = w.Write([]byte(`{}`))
		},
	}, time.Now)
	defer func() { _ = client.Close(context.Background()) }()

	got, err := client.ReadNetworkAgentTaskCompletionPeriod(context.Background(), &Budget{MaxRPCs: 20, ReserveRPCs: 2, MaxBytes: 1 << 20, ReserveBytes: 4096}, 1, 1)
	if err != nil {
		t.Fatalf("ReadNetworkAgentTaskCompletionPeriod: %v", err)
	}
	if !got.HasValue || got.Value != 15 || got.Unit != "minutes" {
		t.Fatalf("setting = %+v, want known 15 minutes", got)
	}
	if releaseCount != 1 {
		t.Fatalf("Ss_Release calls = %d, want 1", releaseCount)
	}
	for _, call := range peer.Calls() {
		if call.Method != "/api/v1.0/Session.StartSession" && call.Method != "/api/v1.0/Session.EndSession" && call.Session != "sess-policy-settings" {
			t.Errorf("%s used session %q, want pinned session", call.Method, call.Session)
		}
	}
}

func TestReadNetworkAgentTaskCompletionPeriodReleasesAfterSectionError(t *testing.T) {
	var releaseCount int
	client, _ := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "sess-policy-settings"),
		"Policy.GetPolicyData": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			_, _ = w.Write([]byte(`{"PxgRetVal":{"type":"params","value":{"KLPOL_ID":1,"KLPOL_PRODUCT":"1103","KLPOL_VERSION":"1.0.0.0"}}}`))
		},
		"Policy.GetPolicyContents": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			_, _ = w.Write([]byte(`{"PxgRetVal":"native-settings-handle"}`))
		},
		"SsContents.SS_GetNames": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			_, _ = w.Write([]byte(`{"PxgRetVal":["86"]}`))
		},
		"SsContents.Ss_Read": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			_, _ = w.Write([]byte(`{"PxgRetVal":[]}`))
		},
		"SsContents.Ss_Release": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			releaseCount++
			_, _ = w.Write([]byte(`{}`))
		},
	}, time.Now)
	defer func() { _ = client.Close(context.Background()) }()

	_, err := client.ReadNetworkAgentTaskCompletionPeriod(context.Background(), &Budget{MaxRPCs: 20, ReserveRPCs: 2, MaxBytes: 1 << 20, ReserveBytes: 4096}, 1, 1)
	if err == nil {
		t.Fatal("expected section decode error")
	}
	if releaseCount != 1 {
		t.Fatalf("Ss_Release calls = %d, want 1 after read error", releaseCount)
	}
}

func TestDecodeNetworkAgentTaskCompletionPeriod(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want int64
		has  bool
	}{
		{name: "missing", raw: `{"type":"params","value":{}}`},
		{name: "present", raw: `{"type":"params","value":{"KLEVP_NF_EVENTS_TO_SERVER_PERIOD":{"type":"params","value":{"KLPRSS_Val":20}}}}`, want: 20, has: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value, has, err := DecodeNetworkAgentTaskCompletionPeriod([]byte(tc.raw))
			if err != nil {
				t.Fatalf("DecodeNetworkAgentTaskCompletionPeriod: %v", err)
			}
			if value != tc.want || has != tc.has {
				t.Fatalf("got (%d, %t), want (%d, %t)", value, has, tc.want, tc.has)
			}
		})
	}
	if _, _, err := DecodeNetworkAgentTaskCompletionPeriod([]byte(`{"type":"params","value":{"KLEVP_NF_EVENTS_TO_SERVER_PERIOD":{"type":"params","value":{"KLPRSS_Val":"untrusted"}}}}`)); err == nil {
		t.Fatal("expected malformed scalar error")
	}
}

func TestNetworkAgentUnsupportedPolicyDoesNotOpenSettings(t *testing.T) {
	var opened strings.Builder
	client, _ := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "sess-policy-settings"),
		"Policy.GetPolicyData": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			_, _ = w.Write([]byte(`{"PxgRetVal":{"type":"params","value":{"KLPOL_ID":1,"KLPOL_PRODUCT":"kesl","KLPOL_VERSION":"12.5"}}}`))
		},
		"Policy.GetPolicyContents": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			opened.WriteString("opened")
			_, _ = w.Write([]byte(`{"PxgRetVal":"must-not-open"}`))
		},
	}, time.Now)
	defer func() { _ = client.Close(context.Background()) }()

	got, err := client.ReadNetworkAgentTaskCompletionPeriod(context.Background(), &Budget{MaxRPCs: 20, ReserveRPCs: 2, MaxBytes: 1 << 20, ReserveBytes: 4096}, 1, 1)
	if err != nil {
		t.Fatalf("ReadNetworkAgentTaskCompletionPeriod: %v", err)
	}
	if got.HasValue || got.UnknownReason != "unsupported_product_version" || opened.Len() != 0 {
		t.Fatalf("setting = %+v, open calls = %q; want unknown unsupported without opening", got, opened.String())
	}
}

func TestReadNetworkAgentTaskCompletionPeriodReleasesAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var releaseCount int
	client, _ := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "sess-policy-settings"),
		"Policy.GetPolicyData": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			_, _ = w.Write([]byte(`{"PxgRetVal":{"type":"params","value":{"KLPOL_ID":1,"KLPOL_PRODUCT":"1103","KLPOL_VERSION":"1.0.0.0"}}}`))
		},
		"Policy.GetPolicyContents": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			_, _ = w.Write([]byte(`{"PxgRetVal":"native-settings-handle"}`))
		},
		"SsContents.SS_GetNames": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			cancel()
			_, _ = w.Write([]byte(`{"PxgRetVal":["86"]}`))
		},
		"SsContents.Ss_Release": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			releaseCount++
			if call.Session != "sess-policy-settings" {
				t.Errorf("Ss_Release session = %q, want pinned session", call.Session)
			}
			_, _ = w.Write([]byte(`{}`))
		},
	}, time.Now)
	defer func() { _ = client.Close(context.Background()) }()

	_, err := client.ReadNetworkAgentTaskCompletionPeriod(ctx, &Budget{MaxRPCs: 20, ReserveRPCs: 2, MaxBytes: 1 << 20, ReserveBytes: 4096}, 1, 1)
	if err == nil {
		t.Fatal("expected canceled read error")
	}
	if releaseCount != 1 {
		t.Fatalf("Ss_Release calls = %d, want 1 after cancellation", releaseCount)
	}
}

func TestReadHostStorageNetworkAgentTaskCompletionPeriodReadsOnlyFixedSection(t *testing.T) {
	client, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "sess-host-settings"),
		"HostGroup.SS_Read": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			var request map[string]any
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode request: %v", err)
			}
			want := map[string]any{
				"strHostName": "ksc-host-1", "strType": "SS_SETTINGS", "strProduct": "1103",
				"strVersion": "1.0.0.0", "strSection": "86",
			}
			if len(request) != len(want) {
				t.Errorf("HostGroup.SS_Read request keys = %v, want exactly %v", request, want)
			}
			for key, value := range want {
				if request[key] != value {
					t.Errorf("HostGroup.SS_Read %s = %v, want %v", key, request[key], value)
				}
			}
			_, _ = w.Write([]byte(`{"PxgRetVal":{"type":"params","value":{"KLEVP_NF_EVENTS_TO_SERVER_PERIOD":{"type":"params","value":{"KLPRSS_Val":0}},"OTHER_SETTING":{"type":"params","value":{"KLPRSS_Val":99}}}}}`))
		},
	}, time.Now)
	defer func() { _ = client.Close(context.Background()) }()

	setting, err := client.ReadHostStorageNetworkAgentTaskCompletionPeriod(context.Background(), &Budget{MaxRPCs: 8, ReserveRPCs: 1, MaxBytes: 1 << 20, ReserveBytes: 4096}, "ksc-host-1")
	if err != nil {
		t.Fatalf("ReadHostStorageNetworkAgentTaskCompletionPeriod: %v", err)
	}
	if !setting.HasValue || setting.Value != 0 || setting.Unit != "minutes" {
		t.Fatalf("setting = %+v, want known zero minutes", setting)
	}
	if len(peer.Calls()) < 2 {
		t.Fatalf("calls = %d, want settings read and session cleanup", len(peer.Calls()))
	}
}

func TestReadHostStorageNetworkAgentTaskCompletionPeriodDistinguishesAbsenceAndAccessDenied(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
		fail bool
	}{
		{name: "missing section", body: `{"PxgError":{"module":"KLPRSS","code":1125,"subcode":0}}`, want: "section_not_present"},
		{name: "missing setting", body: `{"PxgRetVal":{"type":"params","value":{}}}`, want: "not_returned"},
		{name: "access denied", body: `{"PxgError":{"module":"KLSTD","code":1184,"subcode":0}}`, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := routesClient(t, map[string]ktest.HandlerFunc{
				"Session.StartSession": sessionStartHandler(t, "sess-host-settings"),
				"HostGroup.SS_Read": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
					_, _ = w.Write([]byte(tc.body))
				},
			}, time.Now)
			defer func() { _ = client.Close(context.Background()) }()

			setting, err := client.ReadHostStorageNetworkAgentTaskCompletionPeriod(context.Background(), &Budget{MaxRPCs: 8, ReserveRPCs: 1, MaxBytes: 1 << 20, ReserveBytes: 4096}, "ksc-host-1")
			if tc.fail {
				if err == nil || setting.UnknownReason != "" {
					t.Fatalf("setting = %+v, err = %v; want access error", setting, err)
				}
				return
			}
			if err != nil || setting.HasValue || setting.UnknownReason != tc.want {
				t.Fatalf("setting = %+v, err = %v; want unknown %q", setting, err, tc.want)
			}
		})
	}
}
