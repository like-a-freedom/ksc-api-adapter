package kscapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestFindChildGroupsPageOrdersByIDAndUsesRequestedOffset(t *testing.T) {
	starts := make([]int, 0, 2)
	findCalls := 0
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "group-page-session"),
		"HostGroup.FindGroups": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			findCalls++
			var request struct {
				FieldsToOrder []struct {
					Type  string `json:"type"`
					Value struct {
						Name string `json:"Name"`
						Asc  bool   `json:"Asc"`
					} `json:"value"`
				} `json:"vecFieldsToOrder"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode FindGroups request: %v", err)
				return
			}
			if len(request.FieldsToOrder) != 1 || request.FieldsToOrder[0].Type != "params" || request.FieldsToOrder[0].Value.Name != "id" || !request.FieldsToOrder[0].Value.Asc {
				t.Errorf("FindGroups order = %+v, want the unique group id ascending", request.FieldsToOrder)
			}
			writeFindHostsResult(t, w, 101, "children")
		},
		"ChunkAccessor.GetItemsChunk": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
			var request struct {
				Start int `json:"nStart"`
				Count int `json:"nCount"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode group chunk request: %v", err)
				return
			}
			starts = append(starts, request.Start)
			wantCount := 100
			if request.Start == 100 {
				wantCount = 1
			}
			if request.Count != wantCount {
				t.Errorf("chunk count at %d = %d, want %d", request.Start, request.Count, wantCount)
			}
			rows := make([]map[string]any, 0, wantCount)
			for idx := 0; idx < wantCount; idx++ {
				id := 3001 + request.Start + idx
				rows = append(rows, map[string]any{
					"type": "params",
					"value": map[string]any{
						"id":                id,
						"parentId":          20,
						"name":              fmt.Sprintf("Operations branch %03d", request.Start+idx+1),
						"KLGRP_CHLDGRP_CNT": 0,
						"KLGRP_CHLDHST_CNT": 0,
					},
				})
			}
			body, err := json.Marshal(map[string]any{
				"PxgRetVal": len(rows),
				"pChunk":    map[string]any{"KLCSP_ITERATOR_ARRAY": rows},
			})
			if err != nil {
				t.Errorf("encode group chunk: %v", err)
				return
			}
			if _, err := w.Write(body); err != nil {
				t.Errorf("write group chunk: %v", err)
			}
		},
		"ChunkAccessor.Release": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) { writeOK(t, w) },
	}, time.Now)
	defer closeTransport(t, c)

	budget := &Budget{MaxRPCs: 20, MaxBytes: 1 << 20, ReserveRPCs: 2, ReserveBytes: 4096}
	traceID := [16]byte{1, 2, 3}
	if err := c.ensureSession(t.Context(), budget, traceID); err != nil {
		t.Fatalf("ensureSession: %v", err)
	}
	first, err := c.FindChildGroupsPage(t.Context(), budget, traceID, 20, 0, 100, 60)
	if err != nil || len(first.Rows) != 100 || first.Exhausted || !first.HasMore || first.Rows[0].ID != 3001 || first.Rows[99].ID != 3100 {
		t.Fatalf("first page = %+v, err=%v", first, err)
	}
	second, err := c.FindChildGroupsPage(t.Context(), budget, traceID, 20, 100, 1, 60)
	if err != nil || len(second.Rows) != 1 || second.Exhausted || second.HasMore || second.Rows[0].ID != 3101 {
		t.Fatalf("second page = %+v, err=%v", second, err)
	}
	if findCalls != 2 || len(starts) != 2 || starts[0] != 0 || starts[1] != 100 {
		t.Fatalf("FindGroups calls=%d chunk starts=%v, want two ordered windows", findCalls, starts)
	}
	if got := countMethod(peer, "/ChunkAccessor.Release"); got != 2 {
		t.Fatalf("released accessors = %d, want two", got)
	}
}

func TestFindChildGroupsPageRejectsShortWindowWithoutClaimingExhaustion(t *testing.T) {
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "group-short-page-session"),
		"HostGroup.FindGroups": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeFindHostsResult(t, w, 2, "children")
		},
		"ChunkAccessor.GetItemsChunk": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeChunk(t, w, 1, `{"id":3001,"parentId":20,"name":"Operations branch 001"}`)
		},
		"ChunkAccessor.Release": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) { writeOK(t, w) },
	}, time.Now)
	defer closeTransport(t, c)

	budget := &Budget{MaxRPCs: 20, MaxBytes: 1 << 20, ReserveRPCs: 2, ReserveBytes: 4096}
	traceID := [16]byte{4, 5, 6}
	if err := c.ensureSession(t.Context(), budget, traceID); err != nil {
		t.Fatalf("ensureSession: %v", err)
	}
	result, err := c.FindChildGroupsPage(context.Background(), budget, traceID, 20, 0, 2, 60)
	if err == nil || result.Exhausted || result.HasMore {
		t.Fatalf("short window result = %+v, err=%v; want a failed, unconfirmed window", result, err)
	}
	if got := countMethod(peer, "/ChunkAccessor.Release"); got != 1 {
		t.Fatalf("released accessors = %d, want one after the short window", got)
	}
}
