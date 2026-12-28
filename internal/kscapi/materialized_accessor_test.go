package kscapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestMaterializeAccessorBoundsAndReleases(t *testing.T) {
	for _, mode := range []string{"bounded", "malformed chunk", "cleanup failure", "cancelled read"} {
		t.Run(mode, func(t *testing.T) {
			var released atomic.Int32
			c, _ := routesClient(t, map[string]ktest.HandlerFunc{
				"Session.StartSession":        sessionStartHandler(t, "sess"),
				"ChunkAccessor.GetItemsCount": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) { writeJSON(t, w, `{"PxgRetVal":3}`) },
				"ChunkAccessor.GetItemsChunk": func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
					var body struct {
						Count int `json:"nCount"`
					}
					if err := json.Unmarshal(call.Body, &body); err != nil {
						t.Error(err)
					}
					if body.Count != 2 {
						t.Errorf("chunk count=%d; want 2", body.Count)
					}
					if mode == "malformed chunk" {
						writeJSON(t, w, `{"PxgRetVal":2,"pChunk":{"KLCSP_ITERATOR_ARRAY":[]}}`)
						return
					}
					writeJSON(t, w, `{"PxgRetVal":2,"pChunk":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"id":1}},{"type":"params","value":{"id":2}}]}}`)
				},
				"ChunkAccessor.Release": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
					released.Add(1)
					if mode == "cleanup failure" {
						w.WriteHeader(500)
						return
					}
					writeJSON(t, w, `{}`)
				},
			}, time.Now)
			budget := newBudget()
			ctx := t.Context()
			if err := c.ensureSession(ctx, budget, trace()); err != nil {
				t.Fatal(err)
			}
			result, err := c.MaterializeAccessor(ctx, budget, trace(), 2, func() (AccessorHandle, error) {
				if mode == "cancelled read" {
					return AccessorHandle{Accessor: "acc"}, errors.New("read aborted")
				}
				return AccessorHandle{Accessor: "acc"}, nil
			})
			if released.Load() != 1 {
				t.Fatalf("release calls=%d; want 1", released.Load())
			}
			if result.Accessor != "" {
				t.Fatal("returned live accessor")
			}
			if mode == "bounded" {
				if err != nil || len(result.Items) != 2 || result.Count != 3 || !result.HasMore {
					t.Fatalf("result=%+v err=%v", result, err)
				}
			} else if err == nil {
				t.Fatal("expected error")
			}
			if mode == "bounded" {
				wire, err := json.Marshal(result)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(wire), "Accessor") || strings.Contains(string(wire), "acc") {
					t.Fatalf("leaked accessor: %s", wire)
				}
			}
		})
	}
}

func writeJSON(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if _, err := fmt.Fprint(w, body); err != nil {
		t.Error(err)
	}
}
