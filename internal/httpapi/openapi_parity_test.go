package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func TestBusinessRoutesMatchOpenAPIOperationIDs(t *testing.T) {
	specPath := filepath.Join("..", "..", "docs", "openapi.yaml")
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	re := regexp.MustCompile(`(?m)^\s+operationId:\s*([A-Za-z0-9_]+)\s*$`)
	matches := re.FindAllStringSubmatch(string(raw), -1)
	specIDs := make([]string, 0, len(matches))
	for _, m := range matches {
		specIDs = append(specIDs, m[1])
	}
	slices.Sort(specIDs)

	routes := businessRoutes()
	routeIDs := make([]string, 0, len(routes))
	for _, r := range routes {
		routeIDs = append(routeIDs, r.operationID)
	}
	slices.Sort(routeIDs)

	if !slices.Equal(routeIDs, specIDs) {
		t.Fatalf("businessRoutes operationIds != openapi.yaml operationIds\nroutes: %v\nspec:   %v", routeIDs, specIDs)
	}
}

// TestPreviewRoutesHaveNoDescriptor pins the preview model: all 49
// preview routes are descriptor-less dry-run projections of their mutating
// sibling (descriptor resolved from the sibling's operationID at handler
// time), and every non-preview business route must resolve to a descriptor.
func TestPreviewRoutesHaveNoDescriptor(t *testing.T) {
	for _, r := range businessRoutes() {
		_, hasDesc := adapter.LookupDescriptorByOpenAPIID(r.operationID)
		if strings.HasPrefix(r.operationID, "preview") {
			if hasDesc {
				t.Errorf("preview route %s unexpectedly has a descriptor", r.operationID)
			}
			continue
		}
		if r.operationID == "probe" || r.operationID == "unmatched" {
			continue
		}
		if !hasDesc {
			t.Errorf("route %s (%s) has no descriptor", r.method+" "+r.path, r.operationID)
		}
	}
}

// TestGetRoutesHaveReadImpact guards the read-only service mode contract:
// every GET business route must resolve to a descriptor with ImpactRead,
// otherwise a read-only CapabilityPolicy would wrongly reject a safe read
// with 403. Preview routes (no descriptor) are exempt.
func TestGetRoutesHaveReadImpact(t *testing.T) {
	for _, r := range businessRoutes() {
		if r.method != http.MethodGet {
			continue
		}
		desc, ok := adapter.LookupDescriptorByOpenAPIID(r.operationID)
		if !ok {
			continue
		}
		if desc.Impact != adapter.ImpactRead {
			t.Errorf("GET %s (%s) has impact %s, want read", r.path, r.operationID, desc.Impact)
		}
	}
}

func TestEveryMutationChecksHeadersAndReadOnlyPolicyBeforeHandlers(t *testing.T) {
	client, peer := newHTTPTestClient(t, nil)
	defer closeHTTPTestClient(t, client)
	h := newHTTPTestHandler(t, client, slog.New(slog.DiscardHandler), 1, 0)
	placeholder := regexp.MustCompile(`\{[^}]+\}`)
	var audit []adapter.AuditEvent
	h.auditSink = func(_ context.Context, event adapter.AuditEvent) error { audit = append(audit, event); return nil }
	for _, rt := range h.routes {
		d, preview, ok := routeDescriptor(rt)
		if !ok {
			t.Errorf("%s missing descriptor", rt.operationID)
			continue
		}
		path := placeholder.ReplaceAllString(rt.path, "unverified")
		matched, _ := matchRouteFrom(h.routes, rt.method, path)
		if matched.operationID != rt.operationID || matched.serve == nil {
			t.Errorf("unreachable %s via %s %s, got %s", rt.operationID, rt.method, path, matched.operationID)
		}
		if preview {
			parent, _ := matchRouteFrom(h.routes, rt.method, strings.TrimSuffix(path, "/preview"))
			if d.Impact == adapter.ImpactRead || parent.operationID != d.OpenAPIOperationID {
				t.Errorf("unpaired preview %s", rt.operationID)
			}
			continue
		}
		if d.Impact == adapter.ImpactRead {
			continue
		}
		for _, want := range []int{400, 403} {
			req := httptest.NewRequest(rt.method, path, strings.NewReader("invalid"))
			req.Header.Set("Authorization", "Bearer "+bearerCanary)
			req.Header.Set("Content-Type", "application/json")
			if want == 400 {
				req.Header.Set("If-Match", "*")
			}
			rec := httptest.NewRecorder()
			audit = nil
			h.ServeHTTP(rec, req)
			if rec.Code != want || len(audit) != 1 || audit[0].HTTPStatus != want || audit[0].OperationID != d.ID || audit[0].Outcome != adapter.OutcomeRejected || len(audit[0].TargetRefs) != 0 {
				t.Errorf("%s status %d want %d, audits %v", rt.operationID, rec.Code, want, audit)
			}
		}
	}
	if len(peer.Calls()) != 0 {
		t.Fatal("rejected requests reached KSC")
	}
}
