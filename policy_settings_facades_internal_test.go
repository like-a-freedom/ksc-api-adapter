package kscapiadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestHostStoragePolicyObservationValidatesCurrentDeviceAndReadsOneField(t *testing.T) {
	for _, tc := range []struct {
		name         string
		currentAgent string
		wantRead     bool
	}{
		{name: "current instance", currentAgent: "agent-a", wantRead: true},
		{name: "replaced instance", currentAgent: "agent-b", wantRead: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, err := NewReferenceKey(bytes.Repeat([]byte{0x71}, 32))
			if err != nil {
				t.Fatalf("NewReferenceKey: %v", err)
			}
			ref, err := encodeDeviceRef(key, "policy-test-generation", "host-a", "agent-a")
			if err != nil {
				t.Fatalf("encodeDeviceRef: %v", err)
			}
			peer := kscapitest.NewPeer(t)
			ssReads := 0
			var deviceIntents []Intent
			peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) {
				switch call.Method {
				case "/api/v1.0/Session.StartSession":
					kscapitest.WriteSession(t, w, "policy-settings-session")
				case "/api/v1.0/Session.EndSession":
					_, _ = w.Write([]byte(`{}`))
				case "/api/v1.0/HostGroup.GetHostInfo":
					body, marshalErr := json.Marshal(map[string]any{
						"KLHST_WKS_HOSTNAME": "host-a", "KLHST_INSTANCEID": tc.currentAgent,
						"KLHST_WKS_GROUPID": 55, "KLVSRV_ID": 0,
					})
					if marshalErr != nil {
						t.Errorf("marshal host info: %v", marshalErr)
						return
					}
					_, _ = w.Write(append([]byte(`{"PxgRetVal":`), append(body, '}')...))
				case "/api/v1.0/HostGroup.SS_Read":
					ssReads++
					var request map[string]any
					if err := json.Unmarshal(call.Body, &request); err != nil {
						t.Errorf("decode SS_Read request: %v", err)
						return
					}
					want := map[string]any{
						"strHostName": "host-a", "strType": "SS_SETTINGS", "strProduct": "1103",
						"strVersion": "1.0.0.0", "strSection": "86",
					}
					if len(request) != len(want) {
						t.Errorf("SS_Read request = %#v, want only fixed fields %#v", request, want)
					}
					for k, value := range want {
						if request[k] != value {
							t.Errorf("SS_Read %s = %#v, want %#v", k, request[k], value)
						}
					}
					_, _ = w.Write([]byte(`{"PxgRetVal":{"type":"params","value":{"KLEVP_NF_EVENTS_TO_SERVER_PERIOD":{"type":"params","value":{"KLPRSS_Val":17}},"UNSUPPORTED_SETTING":{"value":"must-not-escape"}}}}`))
				default:
					t.Errorf("unexpected KSC call %s", call.Method)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			client, err := NewClient(Config{
				Endpoint: peer.Endpoint(), TargetGeneration: "policy-test-generation", ReferenceKey: key,
				RootCAs: peer.CertPool(), Credentials: func(context.Context) (Credentials, error) {
					return PasswordCredentials("reader", "secret"), nil
				},
				Authorize: func(_ context.Context, intent Intent) error {
					if intent.Operation == OpGetDevice {
						deviceIntents = append(deviceIntents, intent)
					}
					return nil
				},
			})
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			defer func() { _ = client.Close(context.Background()) }()
			got, err := client.Policies().HostStorageNetworkAgentReportingPeriod(context.Background(), ref)
			if tc.wantRead {
				if err != nil || !got.Setting.Known || got.Setting.Value == nil || *got.Setting.Value != 17 || got.HostAppliedAt != nil {
					t.Fatalf("HostStorageNetworkAgentReportingPeriod = %+v, %v", got, err)
				}
			} else if err == nil {
				t.Fatal("expected replaced device instance to be rejected")
			}
			if (ssReads == 1) != tc.wantRead {
				t.Fatalf("SS_Read calls = %d, wantRead=%t", ssReads, tc.wantRead)
			}
			if tc.wantRead {
				if len(deviceIntents) != 1 {
					t.Fatalf("device authorization intents = %d, want 1", len(deviceIntents))
				}
				intent := deviceIntents[0]
				if intent.Operation != OpGetDevice || intent.Impact != ImpactRead || intent.TargetGeneration != "policy-test-generation" ||
					intent.RequestedDevice == nil || *intent.RequestedDevice != ref || intent.ResolvedGroupID == nil || *intent.ResolvedGroupID != 55 ||
					len(intent.Fields) != 1 || intent.Fields[0] != DeviceGroupField {
					t.Fatalf("device authorization intent = %+v, want current device, group 55, and group field", intent)
				}
			}
		})
	}
}
