//go:build contract

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

// TestOpenAPIContract uses the real dispatcher and the same TLS peer as the
// Go/HTTP parity suite. Only synthetic requests and public replies enter the
// schema validator. The shipped adapter has no validator dependency.
func TestOpenAPIContract(t *testing.T) {
	type example struct {
		Method  string
		Path    string
		Status  int
		Headers http.Header
		Body    json.RawMessage
		Request json.RawMessage `json:",omitempty"`
	}
	var suite struct {
		Operations map[string]string
		Writes     map[string]bool
		Examples   []example
	}
	suite.Operations = make(map[string]string)
	suite.Writes = make(map[string]bool)
	for _, r := range businessRoutes() {
		key := r.method + " " + r.path
		if _, ok := suite.Operations[key]; ok || r.serve == nil {
			t.Fatalf("invalid route %s", key)
		}
		suite.Operations[key] = r.operationID
		if d, preview, ok := routeDescriptor(r); ok && !preview && d.Impact != adapter.ImpactRead {
			suite.Writes[key] = d.Precondition != adapter.PreconditionNone
		}
	}
	record := func(method, path string, resp *httptest.ResponseRecorder, request string) {
		suite.Examples = append(suite.Examples, example{
			Method: method, Path: path, Status: resp.Code, Headers: resp.Header(), Body: resp.Body.Bytes(), Request: json.RawMessage(request),
		})
	}
	t.Run("group writes", func(t *testing.T) { exerciseGroupCRUD(t, record) })
	t.Run("move selection", func(t *testing.T) {
		lab := movePeer(t)
		const path = "/v1/devices/move/preview"
		for _, n := range []int{24, 21} {
			input := jsonBody(t, moveDevicesBody{TargetGroupRef: lab.group, DeviceRefs: lab.refs[:n]})
			w := workflowRequest(lab.h, http.MethodPost, path, input)
			if w.Code != 200 {
				t.Fatalf("move selection HTTP %d", w.Code)
			}
			record(http.MethodPost, path, w, input)
		}
	})
	t.Run("task list", func(t *testing.T) {
		h, _, _ := taskListTestPeer(t, sampleTaskRow, 2, nil)
		const path = "/v1/tasks/search"
		const input = `{"name":"Deploy","limit":1}`
		w := workflowRequest(h, http.MethodPost, path, input)
		if w.Code != 200 {
			t.Fatalf("task list HTTP %d", w.Code)
		}
		record(http.MethodPost, path, w, input)
	})
	t.Run("license observations", func(t *testing.T) {
		h, _ := licensePeerWithHosts(t, 1, []string{licenseRow}, []string{licenseHostRow})
		search := workflowRequest(h, http.MethodPost, licenseSearch, `{}`)
		if search.Code != http.StatusOK {
			t.Fatalf("license search HTTP %d: %s", search.Code, search.Body.String())
		}
		record(http.MethodPost, licenseSearch, search, `{}`)
		var selected struct {
			Items []struct {
				Ref string `json:"ref"`
			} `json:"items"`
		}
		if err := json.Unmarshal(search.Body.Bytes(), &selected); err != nil || len(selected.Items) != 1 {
			t.Fatalf("license search selector: %v", err)
		}
		input := fmt.Sprintf(`{"view":"hosts","license_ref":%q,"limit":1}`, selected.Items[0].Ref)
		hosts := workflowRequest(h, http.MethodPost, licenseSearch, input)
		if hosts.Code != http.StatusOK {
			t.Fatalf("license host search HTTP %d: %s", hosts.Code, hosts.Body.String())
		}
		record(http.MethodPost, licenseSearch, hosts, input)
		for _, tc := range []struct {
			name         string
			subscription bool
			endType      int
			state        int
			wantEnd      bool
		}{
			{name: "non-subscription defaults", subscription: false},
			{name: "unlimited", subscription: true, endType: 1},
			{name: "undefined", subscription: true},
			{name: "paused", subscription: true, endType: 2, state: 1},
			{name: "limited active", subscription: true, endType: 2, wantEnd: true},
		} {
			t.Run("subscription "+tc.name, func(t *testing.T) {
				var row struct {
					Type  string         `json:"type"`
					Value map[string]any `json:"value"`
				}
				if err := json.Unmarshal([]byte(licenseRow), &row); err != nil {
					t.Fatal(err)
				}
				row.Value["KLLIC_LICTYPE_IS_SUBSCRIPTION"] = tc.subscription
				row.Value["KLLIC_SUBSCRINFO_ENDDATE"] = map[string]any{"type": "datetime", "value": "2027-01-03T11:00:00Z"}
				row.Value["KLLIC_SUBSCRINFO_ENDDATETYPE"] = tc.endType
				row.Value["KLLIC_SUBSCRINFO_STATE"] = tc.state
				encoded, err := json.Marshal(row)
				if err != nil {
					t.Fatal(err)
				}
				h, _ := licensePeerWithHosts(t, 1, []string{string(encoded)}, nil)
				response := workflowRequest(h, http.MethodPost, licenseSearch, `{}`)
				if response.Code != http.StatusOK {
					t.Fatalf("license subscription search HTTP %d: %s", response.Code, response.Body.String())
				}
				var body struct {
					Items []map[string]json.RawMessage `json:"items"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || len(body.Items) != 1 {
					t.Fatalf("license subscription response decode: %v", err)
				}
				_, hasEnd := body.Items[0]["subscription_end"]
				if hasEnd != tc.wantEnd {
					t.Fatalf("subscription_end present = %t, want %t", hasEnd, tc.wantEnd)
				}
				if !tc.subscription {
					for _, field := range []string{"subscription_end", "subscription_end_type", "subscription_state"} {
						if _, ok := body.Items[0][field]; ok {
							t.Errorf("non-subscription response contains %s", field)
						}
					}
				}
				record(http.MethodPost, licenseSearch, response, `{}`)
			})
		}
	})
	t.Run("device task links", func(t *testing.T) {
		client, _ := newHTTPTestClient(t, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
			switch call.Method {
			case "/api/v1.0/HostGroup.GetHostInfo":
				writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"managed-host","KLHST_INSTANCEID":"agent-1","KLHST_WKS_GROUPID":0,"KLVSRV_ID":0}}`)
			case "/api/v1.0/Tasks.GetAllTasksOfHost":
				writeHTTPResponse(t, w, `{"PxgRetVal":["task-1","task-2"]}`)
			default:
				return false
			}
			return true
		})
		defer closeHTTPTestClient(t, client)
		h := newHTTPTestHandler(t, client, nil, 2, 2)
		key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
		if err != nil {
			t.Fatal(err)
		}
		ref := makeSignedTestDeviceRef(t, key, "http-test-generation", "managed-host", "agent-1")
		response := perform(h, http.MethodGet, "/v1/devices/"+ref.String()+"/tasks", bearerCanary)
		if response.Code != http.StatusOK {
			t.Fatalf("device tasks HTTP %d: %s", response.Code, response.Body.String())
		}
		record(http.MethodGet, "/v1/devices/{ref}/tasks", response, "")
	})
	t.Run("device tags and host removal", func(t *testing.T) {
		exerciseTagAndHostContracts(t, record)
	})
	t.Run("device OS projections", func(t *testing.T) {
		fixture := httpSearchFixture{count: 1, override: func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
			switch call.Method {
			case "/api/v1.0/ChunkAccessor.GetItemsChunk":
				writeHTTPResponse(t, w, `{"PxgRetVal":1,"pChunk":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":`+hostSample+`}]}}`)
			case "/api/v1.0/HostGroup.GetHostInfo":
				writeHTTPResponse(t, w, `{"PxgRetVal":`+hostSample+`}`)
			default:
				return false
			}
			return true
		}}
		client, _, group := newSearchHTTPTestClient(t, fixture, allowHTTPIntent)
		defer closeHTTPTestClient(t, client)
		h := newSearchHTTPTestHandler(t, client, 1<<20)
		input := fmt.Sprintf(`{"group":%q,"fields":["os_version","info_updated_at"],"limit":1}`, group.String())
		search := performSearch(h, "application/json", input)
		if search.Code != http.StatusOK {
			t.Fatalf("device OS search HTTP %d: %s", search.Code, search.Body.String())
		}
		record(http.MethodPost, "/v1/devices/search", search, input)
		var page struct {
			Items []struct {
				Ref string `json:"ref"`
			} `json:"items"`
		}
		if err := json.Unmarshal(search.Body.Bytes(), &page); err != nil || len(page.Items) != 1 {
			t.Fatalf("device OS search result: %v", err)
		}
		path := "/v1/devices/" + page.Items[0].Ref + "?fields=os_version,info_updated_at"
		detail := perform(h, http.MethodGet, path, bearerCanary)
		if detail.Code != http.StatusOK {
			t.Fatalf("device OS detail HTTP %d: %s", detail.Code, detail.Body.String())
		}
		record(http.MethodGet, "/v1/devices/{ref}", detail, "")
		invalid := fmt.Sprintf(`{"group":%q,"filter":{"field":"os_version","op":"eq","value":"Linux"}}`, group.String())
		filtered := performSearch(h, "application/json", invalid)
		if filtered.Code != http.StatusUnprocessableEntity {
			t.Fatalf("filter by OS metadata HTTP %d: %s", filtered.Code, filtered.Body.String())
		}
		record(http.MethodPost, "/v1/devices/search", filtered, invalid)
	})
	t.Run("infrastructure", func(t *testing.T) {
		h, c, _, dev := infraPeer(t)
		ref, e := c.EncodeIntResourceRef(adapter.RefKindServer, 13)
		if e != nil {
			t.Fatal(e)
		}
		record(http.MethodGet, "/v1/topology/servers/{ref}", perform(h, http.MethodGet, "/v1/topology/servers/"+ref.String(), bearerCanary), "")
		record(http.MethodGet, "/v1/update-agents", perform(h, http.MethodGet, "/v1/update-agents", bearerCanary), "")
		record(http.MethodGet, "/v1/update-agents/host/{ref}/display-info", perform(h, http.MethodGet, "/v1/update-agents/host/"+dev[len("/v1/devices/"):]+"/display-info", bearerCanary), "")
		point, e := c.EncodeResourceRef(adapter.RefKindHostRecord, "point-1")
		if e != nil {
			t.Fatal(e)
		}
		record(http.MethodGet, "/v1/update-agents/{ref}/info", perform(h, http.MethodGet, "/v1/update-agents/"+point.String()+"/info", bearerCanary), "")
	})
	t.Run("device account", func(t *testing.T) {
		h, _, _ := accountObserver(t, testDeviceAccount)
		const input = `{"login":"j.doe","domain":"SALES"}`
		record(http.MethodPost, accountSearchPath, workflowRequest(h, http.MethodPost, accountSearchPath, input), input)
	})
	t.Run("managed product builds", func(t *testing.T) {
		h, path := productPeer(t, sampleKSCProducts)
		record(http.MethodGet, "/v1/devices/{ref}/products", perform(h, http.MethodGet, path+"?view=versions", bearerCanary), "")
		record(http.MethodGet, "/v1/devices/{ref}/products", perform(h, http.MethodGet, path, bearerCanary), "")
	})
	t.Run("observed applications", func(t *testing.T) {
		h, _, _, dev := operationalPeer(t, sampleInstalled, nil)
		const input = `{"name":"Desk","version":"12.4"}`
		record(http.MethodPost, catalogPath, workflowRequest(h, http.MethodPost, catalogPath, input), input)
		record(http.MethodPost, "/v1/devices/{ref}/software", workflowRequest(h, http.MethodPost, dev+"/software", input), input)
	})
	t.Run("task evidence", func(t *testing.T) {
		h, _, task, _ := taskEvidencePeer(t, sampleHostState, 1)
		record(http.MethodPost, "/v1/tasks/{ref}/results", workflowRequest(h, http.MethodPost, task+"/results", `{}`), `{}`)
		h, _, task, dev := taskEvidencePeer(t, sampleTaskEvent, 1)
		record(http.MethodPost, "/v1/tasks/{ref}/history", workflowRequest(h, http.MethodPost, task+"/history", sampleTimeRange), sampleTimeRange)
		record(http.MethodPost, "/v1/devices/{ref}/task-history", workflowRequest(h, http.MethodPost, dev, sampleTimeRange), sampleTimeRange)
	})
	t.Run("task run", func(t *testing.T) { exerciseTaskAndPolicyChecks(t, record) })
	t.Run("manual installation receipts", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			stats2JSON string
		}{
			{
				name:       "none_observed",
				stats2JSON: `{"PxgRetVal":{"1":0,"2":0,"4":0,"8":0,"16":0,"32":0,"64":0,"KLTSK_NEED_RBT_CNT":0,"GNRL_COMPLETED_PERCENT":0}}`,
			},
			{
				name:       "observed",
				stats2JSON: `{"PxgRetVal":{"1":0,"2":0,"4":1,"8":0,"16":0,"32":0,"64":0}}`,
			},
			{
				name:       "unknown",
				stats2JSON: `{"PxgRetVal":{"1":0,"2":0,"32":0,"64":0}}`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				lab := newDeploymentRoundTripHTTP(t,
					"deployments.install.create", "tasks.deployment.get", "devices.get", "packages.deployment.get",
				)
				lab.stats2JSON.Store(tc.stats2JSON)
				body := jsonBody(t, lab.input())
				preview := workflowRequest(lab.h, http.MethodPost, "/v1/deployments/install/preview", body)
				if preview.Code != http.StatusOK {
					t.Fatalf("manual installation preview HTTP %d: %s", preview.Code, preview.Body.String())
				}
				var previewBody struct {
					ETag string `json:"etag"`
				}
				if err := json.Unmarshal(preview.Body.Bytes(), &previewBody); err != nil || previewBody.ETag == "" {
					t.Fatalf("decode manual installation preview ETag: body=%s err=%v", preview.Body.String(), err)
				}
				created := deploymentRequestWithIfMatch(lab.h, http.MethodPost, "/v1/deployments/install", body, previewBody.ETag)
				if created.Code != http.StatusCreated {
					t.Fatalf("manual installation create HTTP %d: %s", created.Code, created.Body.String())
				}
				record(http.MethodPost, "/v1/deployments/install", created, body)
			})
		}
	})
	t.Run("task control previews", func(t *testing.T) {
		state := &taskControlHTTPState{running: 1, paused: 1}
		client := newTaskControlHTTPClient(t, state)
		defer closeHTTPTestClient(t, client)
		h := newTaskControlHTTPHandler(t, client)
		ref, err := client.EncodeResourceRef(adapter.RefKindTask, "task-1")
		if err != nil {
			t.Fatal(err)
		}
		for _, action := range []string{"suspend", "resume", "cancel"} {
			path := "/v1/tasks/" + ref.String() + "/" + action + "/preview"
			for _, body := range []string{"{}", ""} {
				request := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
				request.Header.Set("Authorization", "Bearer "+bearerCanary)
				if body != "" {
					request.Header.Set("Content-Type", "application/json")
				}
				response := httptest.NewRecorder()
				h.ServeHTTP(response, request)
				if response.Code != http.StatusOK {
					t.Fatalf("%s preview with body %q: HTTP %d: %s", action, body, response.Code, response.Body.String())
				}
				record(http.MethodPost, "/v1/tasks/{ref}/"+action+"/preview", response, body)
				if body == "" {
					var preview struct {
						ETag string `json:"etag"`
					}
					if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil || preview.ETag == "" {
						t.Fatalf("%s preview ETag: %v", action, err)
					}
					writePath := "/v1/tasks/" + ref.String() + "/" + action
					writeResp := taskControlRequest(h, http.MethodPost, writePath, preview.ETag)
					if writeResp.Code != http.StatusOK {
						t.Fatalf("%s write: HTTP %d: %s", action, writeResp.Code, writeResp.Body.String())
					}
					record(http.MethodPost, "/v1/tasks/{ref}/"+action, writeResp, "")
				}
			}
		}
	})
	add := func(t *testing.T, path string, want int, resp *httptest.ResponseRecorder, request string) {
		t.Helper()
		if resp.Code != want {
			t.Fatalf("%s: HTTP %d want %d", path, resp.Code, want)
		}
		method := http.MethodGet
		if path == "/v1/devices/search" {
			method = http.MethodPost
		}
		record(method, path, resp, request)
	}
	const (
		fields = "/v1/devices/fields"
		roots  = "/v1/groups/roots"
		search = "/v1/devices/search"
	)
	for _, tc := range searchCoverageCases() {
		t.Run(tc.name, func(t *testing.T) {
			denied := false
			client, _, group := newSearchHTTPTestClient(t, tc.fixture, func(context.Context, adapter.Intent) error {
				if denied {
					return errors.New("operation denied")
				}
				return nil
			})
			defer closeHTTPTestClient(t, client)
			h := newSearchHTTPTestHandler(t, client, 1024)
			body := fmt.Sprintf(`{"group":%q,"fields":["display_name"],"limit":1}`, group.String())
			add(t, search, 200, performSearch(h, "application/json", body), body)
			if tc.name != "complete" {
				return
			}
			add(t, roots, 200, perform(h, "GET", roots, bearerCanary), "")
			add(t, fields, 200, perform(h, "GET", fields+"?name=display_name&include=constraints", bearerCanary), "")
			add(t, fields, 200, perform(h, "GET", fields+"?use=filter", bearerCanary), "")
			add(t, fields, 422, perform(h, "GET", fields+"?use=bad", bearerCanary), "")
			for _, path := range []string{roots, search, fields} {
				add(t, path, 401, perform(h, "DELETE", path, ""), "")
				add(t, path, 405, perform(h, "DELETE", path, bearerCanary), "")
			}
			add(t, roots, 422, perform(h, "GET", roots+"?unsupported", bearerCanary), "")
			add(t, search, 413, performSearch(h, "application/json", strings.Repeat(" ", 1025)), "")
			add(t, search, 415, performSearch(h, "text/plain", body), "")
			forged := fmt.Sprintf(`{"group":%q}`, forgeHTTPGroupRef(t, group.String()))
			add(t, search, 404, performSearch(h, "application/json", forged), forged)
			for _, extra := range []string{`"fields":[]`, `"fields":["disabled"]`, `"limit":0`, `"limit":101`, `"filter":{"field":"display_name","op":"eq","value":"demo*"}`,
				`"filter":{"field":"display_name","op":"eq","value":""}`,
				`"filter":{"field":"display_name","op":"eq","value":"\u0000"}`,
				`"filter":{"field":"display_name","op":"eq","value":"` + strings.Repeat("a", 257) + `"}`,
				`"filter":{"field":"fqdn","op":"eq","value":"demo*"}`,
				`"filter":{"field":"display_name","op":"ne","value":"demo"}`,
				`"filter":{"field":"display_name","op":"eq","value":"demo","extra":false}`, `"sort":[{"field":"display_name","order":"bad"}]`, `"sort":[]`, `"sort":[{"field":"status","order":"asc"}]`} {
				invalid := fmt.Sprintf(`{"group":%q,%s}`, group.String(), extra)
				add(t, search, 422, performSearch(h, "application/json", invalid), invalid)
			}
			for _, opts := range []string{`"filter":{"field":"fqdn","op":"eq","value":"demo"}`, `"recursive":false,"fields":["group","agent_version","connection","os","architecture","last_agent_connection"]`, `"count_only":true,"and":[{"field":"status","op":"eq","value":"ok"},{"field":"last_seen","op":"lt","value":"2026-10-25T10:20:30Z"}]`} {
				req := fmt.Sprintf(`{"group":%q,%s}`, group.String(), opts)
				add(t, search, 200, performSearch(h, "application/json", req), req)
			}
			filtered := fmt.Sprintf(`{"group":%q,"fields":["display_name","fqdn","status","last_seen"],"filter":{"field":"display_name","op":"eq","value":"demo"}}`, group.String())
			add(t, search, 200, performSearch(h, "application/json", filtered), filtered)
			sorted := fmt.Sprintf(`{"group":%q,"sort":[{"field":"display_name","order":"asc"}]}`, group.String())
			sortedResult := performSearch(h, "application/json", sorted)
			add(t, search, 200, sortedResult, sorted)
			var page devicePage
			if err := json.Unmarshal(sortedResult.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Items[0].Ref == nil {
				t.Fatal("missing device ref")
			}
			const detail = "/v1/devices/{ref}"
			path := "/v1/devices/" + *page.Items[0].Ref
			add(t, detail, 200, perform(h, "GET", path, bearerCanary), "")
			add(t, detail, 200, perform(h, "GET", path+"?fields=status", bearerCanary), "")
			add(t, detail, 422, perform(h, "GET", path+"?fields=status,status", bearerCanary), "")
			minimal := fmt.Sprintf(`{"group":%q}`, group.String())
			add(t, search, 200, performSearch(h, "application/json", minimal), minimal)
			denied = true
			add(t, detail, 403, perform(h, "GET", path, bearerCanary), "")
			add(t, fields, 403, perform(h, "GET", fields, bearerCanary), "")
			add(t, roots, 403, perform(h, "GET", roots, bearerCanary), "")
			add(t, search, 403, performSearch(h, "application/json", body), body)
			h.SetReady(false)
			add(t, fields, 503, perform(h, "GET", fields, bearerCanary), "")
			add(t, roots, 503, perform(h, "GET", roots, bearerCanary), "")
			add(t, search, 503, performSearch(h, "application/json", body), body)
		})
	}
	t.Run("budget", func(t *testing.T) {
		client, _ := newHTTPTestClientWithLimits(t, nil, adapter.Limits{MaxRPCs: 2})
		defer closeHTTPTestClient(t, client)
		add(t, roots, 429, perform(newHTTPTestHandler(t, client, nil, 1, 1), "GET", roots, bearerCanary), "")
	})
	t.Run("gateway and internal failures", func(t *testing.T) {
		client, _ := newHTTPTestClient(t, func(w http.ResponseWriter, _ *http.Request, _ kscapitest.Call) bool {
			w.WriteHeader(http.StatusUnauthorized)
			return true
		})
		defer closeHTTPTestClient(t, client)
		h := newHTTPTestHandler(t, client, nil, 1, 0)
		add(t, roots, 502, perform(h, "GET", roots, bearerCanary), "")

		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		defer cancel()
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, roots, nil)
		r.Header.Set("Authorization", "Bearer "+bearerCanary)
		timeout := httptest.NewRecorder()
		h.ServeHTTP(timeout, r)
		add(t, roots, 504, timeout, "")

		// Internal invariant failures cannot be selected by a public request.
		// Exercise the exact same error renderer with an injected classification.
		internal := httptest.NewRecorder()
		h.writeOperationError(internal, "req_test", &adapter.Error{Code: adapter.ErrInternalError})
		add(t, roots, 500, internal, "")
	})
	input, err := json.Marshal(suite)
	if err != nil {
		t.Fatalf("invalid handler JSON: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), "python3", "testdata/check_openapi.py", "../../docs/openapi.yaml")
	cmd.Stdin = bytes.NewReader(input)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("OpenAPI validation: %v\n%s", err, output)
	}
}

func exerciseTagAndHostContracts(t *testing.T, record recordResponse) {
	t.Helper()
	const generation = "contract-device-generation"
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration:  generation,
		AllowedImpacts:    []adapter.Impact{adapter.ImpactRead, adapter.ImpactUpdate, adapter.ImpactDestructive},
		RequireIfMatchFor: []adapter.Impact{adapter.ImpactUpdate, adapter.ImpactDestructive},
	})
	if err != nil {
		t.Fatal(err)
	}
	tags := []string{"manual-a"}
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "contract-tag-session")
		case "/api/v1.0/Session.EndSession":
			_, _ = w.Write([]byte(`{}`))
		case "/api/v1.0/HostGroup.GetHostInfo":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"device-guid-1","KLHST_INSTANCEID":"agent-1","KLHST_WKS_GROUPID":12,"KLVSRV_ID":0,"KLHST_WKS_DN":"Device One"}}`)
		case "/api/v1.0/HostTagsApi.GetHostTags":
			items := make([]map[string]any, 0, len(tags))
			for _, tag := range tags {
				items = append(items, map[string]any{"type": "params", "value": map[string]any{"KLHST_TagValue": tag}})
			}
			body, marshalErr := json.Marshal(map[string]any{"PxgRetVal": items})
			if marshalErr != nil {
				t.Errorf("marshal host tags: %v", marshalErr)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write(body)
		case "/api/v1.0/HostsTags.ListTags.GetAllTags":
			writeHTTPResponse(t, w, `{"PxgRetVal":["manual-a","manual-b"]}`)
		case "/api/v1.0/HostsTags.ListTags.SetTags":
			tags = nil
			writeHTTPResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.RemoveHost":
			writeHTTPResponse(t, w, `{}`)
		default:
			t.Errorf("unexpected native method %s", call.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	client, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: generation, ReferenceKey: key, RootCAs: peer.CertPool(),
		Authorize: policy.Authorize, CapabilityPolicy: policy,
		Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("contract-user", "contract-password"), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeHTTPTestClient(t, client)
	h, err := NewHandler(HandlerConfig{Client: client, BearerToken: bearerCanary, MaxInFlight: 1, MaxQueue: 1, Policy: policy})
	if err != nil {
		t.Fatal(err)
	}
	ref := makeSignedTestDeviceRef(t, key, generation, "device-guid-1", "agent-1")
	send := func(method, path, body, ifMatch string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+bearerCanary)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		return response
	}

	allTags := send(http.MethodGet, "/v1/tags", "", "")
	if allTags.Code != http.StatusOK {
		t.Fatalf("GET tags HTTP %d: %s", allTags.Code, allTags.Body.String())
	}
	record(http.MethodGet, "/v1/tags", allTags, "")
	devicePath := "/v1/devices/" + ref.String() + "/tags"
	deviceTags := send(http.MethodGet, devicePath, "", "")
	if deviceTags.Code != http.StatusOK || deviceTags.Header().Get("ETag") == "" {
		t.Fatalf("GET device tags HTTP %d: %s", deviceTags.Code, deviceTags.Body.String())
	}
	record(http.MethodGet, "/v1/devices/{ref}/tags", deviceTags, "")
	change := `{"tag":"manual-a","present":false}`
	preview := send(http.MethodPatch, devicePath+"/preview", change, "")
	if preview.Code != http.StatusOK {
		t.Fatalf("preview device tag HTTP %d: %s", preview.Code, preview.Body.String())
	}
	record(http.MethodPatch, "/v1/devices/{ref}/tags/preview", preview, change)
	updated := send(http.MethodPatch, devicePath, change, deviceTags.Header().Get("ETag"))
	if updated.Code != http.StatusOK {
		t.Fatalf("set device tag HTTP %d: %s", updated.Code, updated.Body.String())
	}
	record(http.MethodPatch, "/v1/devices/{ref}/tags", updated, change)

	deviceETag, err := adapter.DeviceFingerprintETag(12, "Device One")
	if err != nil {
		t.Fatal(err)
	}
	removeBody := `{"host_name":"device-guid-1"}`
	removed := send(http.MethodDelete, "/v1/devices/"+ref.String()+"/host", removeBody, deviceETag.HeaderValue())
	if removed.Code != http.StatusOK {
		t.Fatalf("remove device host HTTP %d: %s", removed.Code, removed.Body.String())
	}
	record(http.MethodDelete, "/v1/devices/{ref}/host", removed, removeBody)
}
