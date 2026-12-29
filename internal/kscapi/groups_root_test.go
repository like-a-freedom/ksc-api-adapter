package kscapi

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestGetGroupDetailsNormalizesOmittedRootParent(t *testing.T) {
	client, _ := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "sess-root"),
		"Session.EndSession": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeRPCJSON(w, map[string]any{})
		},
		"HostGroup.GetGroupInfoEx": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeRPCJSON(w, map[string]any{"PxgRetVal": map[string]any{
				"id": 21, "name": "Unassigned devices", "KLGRP_CHLDGRP_CNT": 0, "KLGRP_CHLDHST_CNT": 2,
			}})
		},
	}, time.Now)
	defer func() {
		if err := client.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	b := &Budget{MaxRPCs: 20, MaxBytes: 1 << 20, ReserveRPCs: 2, ReserveBytes: 4096}
	details, err := client.GetGroupDetails(t.Context(), b, [16]byte{}, 21)
	if err != nil {
		t.Fatalf("GetGroupDetails: %v", err)
	}
	if details.ID != 21 || details.ParentID != -1 || details.Name != "Unassigned devices" || details.ChildGroupCount == nil || *details.ChildGroupCount != 0 {
		t.Fatalf("unexpected root details: %+v", details)
	}
}

func TestGetGroupDetailsRejectsMalformedParent(t *testing.T) {
	client, _ := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "sess-root-malformed"),
		"Session.EndSession": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeRPCJSON(w, map[string]any{})
		},
		"HostGroup.GetGroupInfoEx": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeRPCJSON(w, map[string]any{"PxgRetVal": map[string]any{
				"id": 21, "parentId": "not-an-id", "name": "Unassigned devices",
			}})
		},
	}, time.Now)
	defer func() {
		if err := client.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	b := &Budget{MaxRPCs: 20, MaxBytes: 1 << 20, ReserveRPCs: 2, ReserveBytes: 4096}
	_, err := client.GetGroupDetails(t.Context(), b, [16]byte{}, 21)
	if !errors.Is(err, ErrMalformedResponse) {
		t.Fatalf("GetGroupDetails error = %v, want malformed response", err)
	}
}
