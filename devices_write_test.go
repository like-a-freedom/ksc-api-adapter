package kscapiadapter

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
)

func TestCoreDeviceWritesVerifyWitnessAndScopeBeforePreconditions(t *testing.T) {
	for _, mode := range []string{"stale witness", "denied scope", "unconfirmed state"} {
		for _, operation := range []Operation{OpUpdateDevice, OpMoveDevices, OpDeleteDevice, OpSendDeviceWOL} {
			if mode == "unconfirmed state" && operation != OpUpdateDevice && operation != OpMoveDevices {
				continue
			}
			t.Run(mode+"/"+string(operation), func(t *testing.T) {
				var mutations atomic.Int32
				srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case "/api/v1.0/Session.StartSession":
						_, err := w.Write([]byte(`{"PxgRetVal":"session"}`))
						if err != nil {
							t.Error(err)
						}
					case "/api/v1.0/Session.EndSession":
						_, err := w.Write([]byte(`{}`))
						if err != nil {
							t.Error(err)
						}
					case "/api/v1.0/HostGroup.GetHostInfo":
						instance := "original"
						if mode == "stale witness" {
							instance = "replacement"
						}
						if err := json.NewEncoder(w).Encode(map[string]any{"PxgRetVal": map[string]any{"KLHST_WKS_HOSTNAME": "host", "KLHST_INSTANCEID": instance, "KLVSRV_ID": 0, "KLHST_WKS_GROUPID": 10, "KLHST_WKS_DN": "device"}}); err != nil {
							t.Error(err)
						}
					default:
						mutations.Add(1)
						_, err := w.Write([]byte(`{}`))
						if err != nil {
							t.Error(err)
						}
					}
				}))
				defer srv.Close()
				pool := x509.NewCertPool()
				pool.AddCert(srv.Certificate())
				key, err := NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
				if err != nil {
					t.Fatal(err)
				}
				var audit AuditEvent
				c, err := NewClient(Config{Endpoint: srv.URL, TargetGeneration: "gen", ReferenceKey: key, RootCAs: pool,
					Credentials: func(context.Context) (Credentials, error) { return PasswordCredentials("u", "p"), nil },
					AuditSink:   func(_ context.Context, event AuditEvent) error { audit = event; return nil },
					Authorize: func(_ context.Context, i Intent) error {
						if mode == "denied scope" && i.ResolvedGroupID != nil {
							return ErrPolicyDenied
						}
						return nil
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := c.Close(context.Background()); err != nil {
						t.Error(err)
					}
				}()
				ref, err := encodeDeviceRef(key, "gen", "host", "original")
				if err != nil {
					t.Fatal(err)
				}
				group, err := encodeGroupChildRef(key, "gen", 20)
				if err != nil {
					t.Fatal(err)
				}
				tagGroup, tagName := 1, "stale"
				if mode == "unconfirmed state" {
					tagGroup, tagName = 10, "device"
				}
				stale, err := DeviceFingerprintETag(tagGroup, tagName)
				if err != nil {
					t.Fatal(err)
				}
				var race string
				switch operation {
				case OpUpdateDevice:
					var out WriteOutcome[Device]
					out, err = c.Devices().Update(context.Background(), ref, DeviceUpdateInput{DisplayName: "new"}, WriteOptions{IfMatch: stale})
					race = out.Race
				case OpMoveDevices:
					var out BulkWriteOutcome
					out, err = c.Devices().Move(context.Background(), MoveDevicesInput{DeviceRefs: []DeviceRef{ref}, TargetGroupRef: group, ExpectedETags: map[string]string{ref.String(): stale.HeaderValue()}})
					race = out.Race
				case OpDeleteDevice:
					_, err = c.Devices().Delete(context.Background(), ref, WriteOptions{IfMatch: stale})
				case OpSendDeviceWOL:
					_, err = c.Devices().SendWOL(context.Background(), ref)
				}
				var apiErr *Error
				wantCode, wantMutations := ErrNotFound, int32(0)
				if mode == "unconfirmed state" {
					wantCode, wantMutations = ErrOutcomeUnknown, 1
					if race != "possible" {
						t.Fatalf("race=%q; want possible", race)
					}
					if audit.Outcome != OutcomeUnknown || audit.Guarantee != "" {
						t.Fatalf("audit overclaims unknown write: %+v", audit)
					}
				}
				if !errors.As(err, &apiErr) || apiErr.Code != wantCode {
					t.Fatalf("error = %v; want %s", err, wantCode)
				}
				if mutations.Load() != wantMutations {
					t.Fatalf("dispatched %d mutations", mutations.Load())
				}
			})
		}
	}
}

func TestCoreWriteUnknownClassification(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		uncertain bool
	}{
		{"lost reply", &kscapi.TransportError{ReplayUnsafe: true, Phase: "response", Err: errors.New("lost")}, true},
		{"read failure", &kscapi.TransportError{Phase: "response", Err: errors.New("lost")}, false},
		{"explicit native rejection", &kscapi.TransportError{ReplayUnsafe: true, PxgError: &kscapi.PxgError{Code: 1186, Module: "KLSTD"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if coreWriteUncertain(tc.err) != tc.uncertain {
				t.Fatalf("uncertain classification for %v", tc.err)
			}
		})
	}
	out, err := uncertainCoreWrite[Device](OpUpdateDevice, "/v1/devices/ref", errors.New("lost"))
	if out.Outcome != OutcomeUnknown || out.Reconcile == nil || !strings.Contains(out.Reconcile.Href, "devices") || err == nil {
		t.Fatalf("outcome=%+v err=%v", out, err)
	}
}

func TestCoreWritesEnforceMandatoryETagBeforeIO(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled wins", true: "required ETag"}[enabled], func(t *testing.T) {
			impacts := []Impact{ImpactRead}
			var allow []string
			if enabled {
				allow = []string{"groups.child.*"}
				impacts = append(impacts, ImpactUpdate, ImpactDestructive)
			}
			policy, err := NewCapabilityPolicy(CapabilityPolicyConfig{TargetGeneration: "gen", AllowedImpacts: impacts, AllowOperations: allow, RequireIfMatchFor: []Impact{ImpactUpdate, ImpactDestructive}})
			if err != nil {
				t.Fatal(err)
			}
			key, err := NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
			if err != nil {
				t.Fatal(err)
			}
			var records []AuditEvent
			c, err := NewClient(Config{Endpoint: "https://example.invalid:13299", TargetGeneration: "gen", ReferenceKey: key, CapabilityPolicy: policy, AuditSink: func(_ context.Context, e AuditEvent) error { records = append(records, e); return nil }, Credentials: func(context.Context) (Credentials, error) {
				t.Error("credentials called before precondition check")
				return PasswordCredentials("u", "p"), nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := c.Close(context.Background()); err != nil {
					t.Error(err)
				}
			}()
			ref, err := encodeDeviceRef(key, "gen", "host", "instance")
			if err != nil {
				t.Fatal(err)
			}
			group, err := encodeGroupChildRef(key, "gen", 20)
			if err != nil {
				t.Fatal(err)
			}
			calls := []func() error{
				func() error { return c.Delivery().SetUpdateAgentsAutoAssign(t.Context(), true) },
				func() error {
					_, err := c.Devices().Update(context.Background(), ref, DeviceUpdateInput{DisplayName: "new"}, WriteOptions{})
					return err
				},
				func() error { _, err := c.Devices().Delete(context.Background(), ref, WriteOptions{}); return err },
				func() error {
					_, err := c.Devices().Move(context.Background(), MoveDevicesInput{DeviceRefs: []DeviceRef{ref}, TargetGroupRef: group})
					return err
				},
				func() error {
					_, err := c.Groups().Update(context.Background(), group, UpdateGroupInput{Name: "new"}, WriteOptions{})
					return err
				},
				func() error { _, err := c.Groups().Delete(context.Background(), group, WriteOptions{}); return err },
			}
			for i, call := range calls {
				var apiErr *Error
				err := call()
				want := ErrForbidden
				if enabled {
					want = ErrPreconditionRequired
				}
				if !errors.As(err, &apiErr) || apiErr.Code != want {
					t.Fatalf("error=%v; want %s", err, want)
				}
				if len(records) != i+1 || records[i].ErrorCode != want || records[i].Outcome != OutcomeRejected || records[i].TraceID == records[i].RequestID || len(records[i].TraceID) != 32 {
					t.Fatalf("invalid direct client audit for call %d: %+v", i, records)
				}
			}
		})
	}
}

func TestCoreMoveRejectsDuplicateAndInvalidTargetETagsBeforeIO(t *testing.T) {
	key, err := NewReferenceKey([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	ref, err := encodeDeviceRef(key, "gen", "host", "instance")
	if err != nil {
		t.Fatal(err)
	}
	group, err := encodeGroupChildRef(key, "gen", 20)
	if err != nil {
		t.Fatal(err)
	}
	tag, err := DeviceFingerprintETag(10, "device")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		refs []DeviceRef
		tags map[string]string
	}{
		{"duplicate reference", []DeviceRef{ref, ref}, nil},
		{"unknown ETag target", []DeviceRef{ref}, map[string]string{"other": tag.HeaderValue()}},
		{"weak ETag", []DeviceRef{ref}, map[string]string{ref.String(): `W/"weak"`}},
		{"empty ETag", []DeviceRef{ref}, map[string]string{ref.String(): ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewClient(Config{Endpoint: "https://example.invalid:13299", TargetGeneration: "gen", ReferenceKey: key, Authorize: func(context.Context, Intent) error { return nil }, Credentials: func(context.Context) (Credentials, error) {
				t.Fatal("I/O attempted before validation")
				return Credentials{}, nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := c.Close(context.Background()); err != nil {
					t.Error(err)
				}
			}()
			_, err = c.Devices().Move(context.Background(), MoveDevicesInput{DeviceRefs: tc.refs, TargetGroupRef: group, ExpectedETags: tc.tags})
			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Code != ErrInvalidRequest {
				t.Fatalf("error=%v; want invalid_request", err)
			}
		})
	}
}
