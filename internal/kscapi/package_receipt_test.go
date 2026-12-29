package kscapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"encoding/json/jsontext"
	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestDecodePackageCreationID(t *testing.T) {
	tests := []struct {
		name    string
		retVal  string
		wantID  int64
		wantErr bool
	}{
		{
			name:   "package params",
			retVal: `{"type":"params","value":{"KLPKG_NPI_PKGID":42,"KLPKG_NPI_NAME":"Marker"}}`,
			wantID: 42,
		},
		{
			name:   "highest param int",
			retVal: `{"KLPKG_NPI_PKGID":2147483647}`,
			wantID: 2147483647,
		},
		{name: "missing identity", retVal: `{"KLPKG_NPI_NAME":"Marker"}`, wantErr: true},
		{name: "null params", retVal: `null`, wantErr: true},
		{name: "scalar", retVal: `42`, wantErr: true},
		{name: "string identity", retVal: `{"KLPKG_NPI_PKGID":"42"}`, wantErr: true},
		{name: "zero identity", retVal: `{"KLPKG_NPI_PKGID":0}`, wantErr: true},
		{name: "negative identity", retVal: `{"KLPKG_NPI_PKGID":-1}`, wantErr: true},
		{name: "out of range identity", retVal: `{"KLPKG_NPI_PKGID":2147483648}`, wantErr: true},
		{name: "fractional identity", retVal: `{"KLPKG_NPI_PKGID":42.5}`, wantErr: true},
		{name: "malformed params", retVal: `{"type":"params","value":[]}`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodePackageCreationID(Envelope{PxgRetVal: jsontext.Value(tt.retVal)})
			if tt.wantErr {
				if !errors.Is(err, ErrMalformedResponse) {
					t.Fatalf("decodePackageCreationID() error = %v, want %v", err, ErrMalformedResponse)
				}
				return
			}
			if err != nil {
				t.Fatalf("decodePackageCreationID() error = %v", err)
			}
			if got != tt.wantID {
				t.Fatalf("decodePackageCreationID() = %d, want %d", got, tt.wantID)
			}
		})
	}
}

func TestRecordNewPackageMethodsDecodeIdentityFromParams(t *testing.T) {
	ids := map[string]int64{
		"PackagesApi.RecordNewPackage":  41,
		"PackagesApi.RecordNewPackage2": 42,
		"PackagesApi.RecordNewPackage3": 43,
	}

	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "sess-package-receipt"),
		"PackagesApi.RecordNewPackage": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeRPCJSON(w, map[string]any{"PxgRetVal": map[string]any{
				"type": "params", "value": map[string]any{"KLPKG_NPI_PKGID": ids["PackagesApi.RecordNewPackage"]},
			}})
		},
		"PackagesApi.RecordNewPackage2": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeRPCJSON(w, map[string]any{"PxgRetVal": map[string]any{
				"type": "params", "value": map[string]any{"KLPKG_NPI_PKGID": ids["PackagesApi.RecordNewPackage2"]},
			}})
		},
		"PackagesApi.RecordNewPackage3": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			writeRPCJSON(w, map[string]any{"PxgRetVal": map[string]any{
				"type": "params", "value": map[string]any{"KLPKG_NPI_PKGID": ids["PackagesApi.RecordNewPackage3"]},
			}})
		},
	}, time.Now)
	defer func() { _ = c.Close(context.Background()) }()

	tests := []struct {
		name string
		call func() (int64, error)
		want int64
	}{
		{
			name: "RecordNewPackage",
			call: func() (int64, error) {
				return c.RecordNewPackage(context.Background(), newBudget(), "Marker", "marker.deb", "", "Marker", "1.0", "Marker", "1.0")
			},
			want: ids["PackagesApi.RecordNewPackage"],
		},
		{
			name: "RecordNewPackage2",
			call: func() (int64, error) {
				return c.RecordNewPackage2(context.Background(), newBudget(), "Marker", "marker.deb", "", "Marker", "1.0", "Marker", "1.0")
			},
			want: ids["PackagesApi.RecordNewPackage2"],
		},
		{
			name: "RecordNewPackage3",
			call: func() (int64, error) {
				return c.RecordNewPackage3(context.Background(), newBudget(), "marker.deb", map[string]any{"KLPKG_NAME": "Marker"})
			},
			want: ids["PackagesApi.RecordNewPackage3"],
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.call()
			if err != nil {
				t.Fatalf("record package: %v", err)
			}
			if got != tt.want {
				t.Fatalf("record package ID = %d, want %d", got, tt.want)
			}
		})
	}

	var got int
	for _, call := range peer.Calls() {
		if _, ok := ids[strings.TrimPrefix(call.Method, "/api/v1.0/")]; ok {
			got++
		}
	}
	if got != len(ids) {
		t.Fatalf("package creation RPC count = %d, want %d", got, len(ids))
	}
}

func TestRecordNewPackageMalformedReceiptIsNotReplayed(t *testing.T) {
	var calls atomic.Int32
	c, peer := routesClient(t, map[string]ktest.HandlerFunc{
		"Session.StartSession": sessionStartHandler(t, "sess-package-receipt"),
		"PackagesApi.RecordNewPackage3": func(w http.ResponseWriter, _ *http.Request, _ ktest.Call) {
			calls.Add(1)
			writeRPCJSON(w, map[string]any{"PxgRetVal": map[string]any{"KLPKG_NPI_NAME": "Marker"}})
		},
	}, time.Now)
	defer func() { _ = c.Close(context.Background()) }()

	if _, err := c.RecordNewPackage3(context.Background(), newBudget(), "marker.deb", map[string]any{"KLPKG_NAME": "Marker"}); !errors.Is(err, ErrMalformedResponse) {
		t.Fatalf("RecordNewPackage3() error = %v, want %v", err, ErrMalformedResponse)
	}

	if got := calls.Load(); got != 1 {
		t.Fatalf("package creation RPC count = %d, want 1", got)
	}
	if got := len(peer.Calls()); got != 2 {
		t.Fatalf("total RPC count = %d, want 2 (one session start and one package creation)", got)
	}
}
