package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

var routeDriveShapes = []string{
	`1`,
	`"coverage"`,
	`true`,
	`{}`,
	`[]`,
	`{"id":1,"name":"coverage"}`,
	`{"type":"params","value":{"id":1,"name":"coverage","nId":1}}`,
	`"1"`,
	`0`,
}

var routeParamPattern = regexp.MustCompile(`\{[^}]+\}`)

// TestRoutesCoverageDrive sends one authenticated request per registered
// route per path-parameter variant against a fake KSC peer with rotating
// result shapes. Any HTTP status is accepted; the drive exists to execute
// handler decode, dispatch, and render paths for every route.
func TestRoutesCoverageDrive(t *testing.T) {
	var shape atomic.Int64
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "route-drive-session")
		case "/api/v1.0/Session.EndSession":
			writeHTTPResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeHTTPResponse(t, w, `{"PxgRetVal":1,"strAccessor":"acc"}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeHTTPResponse(t, w, `{"PxgRetVal":55,"strAccessor":"acc"}`)
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			var req struct {
				ID         int      `json:"nGroupId"`
				Attributes []string `json:"pArrAttributes"`
			}
			_ = json.Unmarshal(call.Body, &req)
			params := map[string]any{"id": req.ID, "name": "coverage"}
			for _, attr := range req.Attributes {
				switch {
				case attr == "id" || attr == "name":
				case strings.Contains(attr, "Date") || strings.Contains(attr, "date"):
					params[attr] = "2026-01-01T00:00:00Z"
				case strings.HasSuffix(attr, "Id") || strings.HasSuffix(attr, "ID") || strings.Contains(attr, "_CNT"):
					params[attr] = 0
				default:
					params[attr] = "coverage"
				}
			}
			raw, _ := json.Marshal(params)
			writeHTTPResponse(t, w, `{"PxgRetVal":`+string(raw)+`}`)
		case "/api/v1.0/HostGroup.GetHostInfo":
			writeHTTPResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"coverage-host","KLHST_INSTANCEID":"coverage-instance","KLHST_WKS_GROUPID":55,"KLVSRV_ID":0},"strAccessor":"acc"}`)
		case "/api/v1.0/HostGroup.FindHosts":
			writeHTTPResponse(t, w, `{"PxgRetVal":1,"strAccessor":"acc"}`)
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			kscapitest.WriteChunk(t, w, []map[string]any{{
				"KLHST_WKS_HOSTNAME": "coverage-host",
				"KLHST_INSTANCEID":   "coverage-instance",
				"KLHST_WKS_GROUPID":  55,
				"KLVSRV_ID":          0,
			}})
		case "/api/v1.0/ChunkAccessor.Release":
			writeHTTPResponse(t, w, `{}`)
		default:
			idx := int(shape.Load()) % len(routeDriveShapes)
			writeHTTPResponse(t, w, `{"PxgRetVal":`+routeDriveShapes[idx]+`,"strAccessor":"acc"}`)
		}
	})
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x43}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	client, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "route-drive-generation", ReferenceKey: key,
		RootCAs: peer.CertPool(), ServiceMode: true,
		Authorize: func(context.Context, adapter.Intent) error { return nil },
		Limits:    adapter.Limits{Timeout: 5 * time.Second, CleanupTimeout: time.Second},
		Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("route-drive-user", passwordCanary), nil
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration: "route-drive-generation",
		AllowedImpacts: []adapter.Impact{
			adapter.ImpactRead, adapter.ImpactUpdate, adapter.ImpactExecute, adapter.ImpactDestructive,
		},
	})
	if err != nil {
		t.Fatalf("NewCapabilityPolicy: %v", err)
	}
	handler, err := NewHandler(HandlerConfig{Client: client, BearerToken: bearerCanary, MaxInFlight: 4, MaxQueue: 4, Logger: slog.New(slog.DiscardHandler), Policy: policy})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	roots, err := client.Groups().Roots(ctx)
	if err != nil || len(roots.Items) == 0 {
		t.Fatalf("mint group ref: err=%v items=%d", err, len(roots.Items))
	}
	groupRef := roots.Items[len(roots.Items)-1].Ref
	variants := []string{groupRef.String(), "1", "coverage"}

	page, serr := client.Devices().Search(ctx, adapter.DeviceQuery{
		Group: groupRef, Fields: []adapter.DeviceField{adapter.DisplayName}, Limit: 1,
	})
	if serr == nil && len(page.Items) > 0 && page.Items[0].Ref != nil {
		dev := page.Items[0].Ref.String()
		variants = append(variants, dev, groupRef.String()+"~"+dev, dev+"~"+groupRef.String())
	} else {
		t.Logf("device ref unavailable in route drive: %v", serr)
	}

	routes := businessRoutes()
	requests := 0
	statusCounts := map[int]int{}
	codeCounts := map[string]int{}
	var contractViolations []string
	for pass := 0; pass < 3; pass++ {
		for ri, rt := range routes {
			for vi, variant := range variants {
				shape.Store(int64(pass*3 + ri + vi))
				path := routeParamPattern.ReplaceAllString(rt.path, variant)
				var body *bytes.Reader
				if rt.method != http.MethodGet && rt.method != http.MethodDelete {
					body = bytes.NewReader([]byte(`{}`))
				} else {
					body = bytes.NewReader(nil)
				}
				req := httptest.NewRequest(rt.method, path, body)
				req.Header.Set("Authorization", "Bearer "+bearerCanary)
				if rt.method != http.MethodGet && rt.method != http.MethodDelete && rt.method != http.MethodHead {
					req.Header.Set("Content-Type", "application/json")
				}
				if pass == 1 && rt.method != http.MethodGet && rt.method != http.MethodHead {
					req.Header.Set("If-Match", `"fp1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"`)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				requests++
				statusCounts[rec.Code]++
				violation := ""
				switch {
				case rec.Code >= 400:
					var prob struct {
						Status    int    `json:"status"`
						Code      string `json:"code"`
						RequestID string `json:"request_id"`
					}
					ct := rec.Header().Get("Content-Type")
					if !strings.HasPrefix(ct, "application/problem+json") {
						violation = "error response is not problem+json"
					} else if err := json.Unmarshal(rec.Body.Bytes(), &prob); err != nil {
						violation = "error response is not valid problem+json"
					} else if prob.Status != rec.Code || prob.Code == "" || prob.RequestID == "" {
						violation = "problem does not match HTTP status/code/request_id"
					}
				case rec.Code == http.StatusOK && !json.Valid(rec.Body.Bytes()):
					violation = "200 response is not valid JSON"
				}
				if violation != "" && len(contractViolations) < 15 {
					contractViolations = append(contractViolations, rt.method+" "+path+" variant="+variant+": "+violation)
				}
				var prob struct {
					Code string `json:"code"`
				}
				if json.Unmarshal(rec.Body.Bytes(), &prob) == nil && prob.Code != "" {
					codeCounts[prob.Code]++
				}
				if rec.Code == 0 || rec.Code >= 600 {
					t.Errorf("route %s %s variant %q: implausible status %d", rt.method, path, variant, rec.Code)
				}
			}
		}
	}
	t.Logf("route drive requests=%d routes=%d variants=%d statuses=%v codes=%v", requests, len(routes), len(variants), statusCounts, codeCounts)
	if n := statusCounts[http.StatusInternalServerError]; n != 0 {
		t.Errorf("drive produced %d internal_error responses, want 0", n)
	}
	for _, violation := range contractViolations {
		t.Errorf("contract violation: %s", violation)
	}
	if requests == 0 {
		t.Fatal("no routes exercised")
	}
}

// fakeNativeTransportError stands in for the native transport error at the
// HTTP boundary: the boundary test forbids importing the native package, so
// operationProblem matches the structural interface. End-to-end coverage of
// the real type lives in TestRoutesCoverageDrive (no 500s allowed).
type fakeNativeTransportError struct {
	unavailable bool
	resource    bool
}

func (e *fakeNativeTransportError) Error() string             { return "fake native transport error" }
func (e *fakeNativeTransportError) Unavailable() bool         { return e.unavailable }
func (e *fakeNativeTransportError) ResourceUnavailable() bool { return e.resource }

// TestOperationProblemTransportErrorMapping pins the contract that raw native
// transport errors from generic facades surface as upstream problems, never
// as 500 internal_error.
func TestOperationProblemTransportErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"malformed ack", &fakeNativeTransportError{}, http.StatusBadGateway, string(adapter.ErrUpstreamError)},
		{"wrapped malformed", fmt.Errorf("wrap: %w", &fakeNativeTransportError{}), http.StatusBadGateway, string(adapter.ErrUpstreamError)},
		{"unavailable", &fakeNativeTransportError{unavailable: true}, http.StatusServiceUnavailable, string(adapter.ErrUnavailable)},
		{"resource unavailable", &fakeNativeTransportError{resource: true}, http.StatusNotFound, string(adapter.ErrNotFound)},
	}
	for _, tc := range cases {
		status, code, _ := operationProblem(tc.err)
		if status != tc.wantStatus || code != tc.wantCode {
			t.Errorf("%s: operationProblem = (%d, %q), want (%d, %q)", tc.name, status, code, tc.wantStatus, tc.wantCode)
		}
	}
}
