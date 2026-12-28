package kscapi

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ktest "github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

// driveShapes are candidate PxgRetVal payloads rotated across the drive so
// that each native operation sees scalar, string, boolean, object, and array
// results. Decode failures are expected for most shapes; the drive exists to
// execute operation parameter building, transport, and decode paths.
var driveShapes = []string{
	`1`,
	`"coverage"`,
	`true`,
	`{}`,
	`[]`,
	`{"id":1,"name":"coverage"}`,
	`{"type":"params","value":{"id":1,"name":"coverage"}}`,
	`0`,
}

var (
	driveContextType = reflect.TypeOf((*context.Context)(nil)).Elem()
	driveBudgetType  = reflect.TypeOf((*Budget)(nil))
	errorType        = reflect.TypeOf((*error)(nil)).Elem()
	driveTimeType    = reflect.TypeOf(time.Time{})
	asyncRunnerType  = reflect.TypeOf((*AsyncActionRunner)(nil))
)

// driveRunner is the real async runner bound to the fake peer, installed by
// TestNativeOpsCoverageDrive before filling arguments. A zero-value runner
// panics inside Poll, which would hide the operation's own behavior.
var driveRunner *AsyncActionRunner

func driveFill(t reflect.Type, ctx context.Context, depth int) reflect.Value {
	if t == asyncRunnerType && driveRunner != nil {
		return reflect.ValueOf(driveRunner)
	}
	if t == driveContextType {
		return reflect.ValueOf(ctx)
	}
	if t == driveBudgetType {
		return reflect.ValueOf(newBudget())
	}
	if t == driveTimeType {
		return reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	}
	if depth > 5 {
		return reflect.Zero(t)
	}
	switch t.Kind() {
	case reflect.String:
		if t.Name() == "RawMessage" {
			return reflect.ValueOf([]byte("{}")).Convert(t)
		}
		v := reflect.New(t).Elem()
		v.SetString("coverage")
		return v
	case reflect.Bool:
		v := reflect.New(t).Elem()
		v.SetBool(true)
		return v
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v := reflect.New(t).Elem()
		v.SetInt(1)
		return v
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v := reflect.New(t).Elem()
		v.SetUint(1)
		return v
	case reflect.Float32, reflect.Float64:
		v := reflect.New(t).Elem()
		v.SetFloat(1)
		return v
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			v := reflect.MakeSlice(t, 2, 2)
			v.Index(0).SetUint('x')
			v.Index(1).SetUint('y')
			return v
		}
		v := reflect.MakeSlice(t, 1, 1)
		v.Index(0).Set(driveFill(t.Elem(), ctx, depth+1))
		return v
	case reflect.Map:
		v := reflect.MakeMapWithSize(t, 1)
		v.SetMapIndex(driveFill(t.Key(), ctx, depth+1), driveFill(t.Elem(), ctx, depth+1))
		return v
	case reflect.Pointer:
		v := reflect.New(t.Elem())
		v.Elem().Set(driveFill(t.Elem(), ctx, depth+1))
		return v
	case reflect.Struct:
		v := reflect.New(t).Elem()
		for i := 0; i < t.NumField(); i++ {
			field := t.Field(i)
			if field.PkgPath != "" {
				continue
			}
			v.Field(i).Set(driveFill(field.Type, ctx, depth+1))
		}
		return v
	case reflect.Func:
		fn := reflect.MakeFunc(t, func([]reflect.Value) []reflect.Value {
			outs := make([]reflect.Value, t.NumOut())
			for i := range outs {
				outs[i] = reflect.Zero(t.Out(i))
			}
			return outs
		})
		return fn
	case reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return reflect.Zero(t)
		}
		v := reflect.New(t).Elem()
		if t.Len() > 0 {
			v.Index(0).Set(driveFill(t.Elem(), ctx, depth+1))
		}
		return v
	default:
		return reflect.Zero(t)
	}
}

func driveArgs(mt reflect.Type, ctx context.Context) []reflect.Value {
	numIn := mt.NumIn()
	args := make([]reflect.Value, 0, numIn-1)
	for i := 1; i < numIn; i++ { // skip receiver
		pt := mt.In(i)
		if mt.IsVariadic() && i == numIn-1 {
			args = append(args, driveFill(pt.Elem(), ctx, 1))
			continue
		}
		args = append(args, driveFill(pt, ctx, 0))
	}
	return args
}

// TestNativeOpsCoverageDrive calls every exported native operation against a
// fake KSC peer once per response shape. Errors are expected and ignored.
func TestNativeOpsCoverageDrive(t *testing.T) {
	var shape atomic.Int32
	peer := ktest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, _ *http.Request, call ktest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			ktest.WriteSession(t, w, "drive-session")
		case "/api/v1.0/Session.EndSession":
			writeOK(t, w)
		default:
			idx := int(shape.Load()) % len(driveShapes)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"PxgRetVal":` + driveShapes[idx] + `,"strAccessor":"acc"}`))
		}
	})
	client, err := NewClient(testTransportConfig(peer.Endpoint(), peer.CertPool(), nil))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	driveRunner = client.NewAsyncActionRunner()

	cv := reflect.ValueOf(client)
	ct := cv.Type()
	methods := make([]reflect.Method, 0, ct.NumMethod())
	for i := 0; i < ct.NumMethod(); i++ {
		m := ct.Method(i)
		if m.Name == "String" || m.Name == "GoString" || strings.HasPrefix(m.Name, "New") {
			continue
		}
		methods = append(methods, m)
	}
	if len(methods) == 0 {
		t.Fatal("no native methods found")
	}

	calls := 0
	panics := 0
	successMethods := map[string]bool{}
	var panicNames []string
	for s := range driveShapes {
		shape.Store(int32(s))
		for _, method := range methods {
			func() {
				defer func() {
					if r := recover(); r != nil {
						panics++
						panicNames = append(panicNames, method.Name+": "+fmt.Sprint(r))
					}
				}()
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Millisecond)
				defer cancel()
				outs := cv.MethodByName(method.Name).Call(driveArgs(method.Type, ctx))
				calls++
				if len(outs) == 0 {
					successMethods[method.Name] = true
				} else if last := outs[len(outs)-1]; last.Type().Implements(errorType) {
					if last.IsNil() {
						successMethods[method.Name] = true
					}
				} else {
					successMethods[method.Name] = true
				}
			}()
		}
	}
	t.Logf("native ops drive calls=%d panics=%d methods=%d succeeded=%d", calls, panics, len(methods), len(successMethods))
	if panics != 0 {
		t.Fatalf("native operations panicked (%d): %v", panics, panicNames)
	}
	if want := len(methods) * len(driveShapes); calls != want {
		t.Errorf("calls = %d, want %d (every method in every shape round)", calls, want)
	}
	// At least 300 of 693 operations must decode successfully in at least one
	// shape round; fewer means the transport or decode contract regressed.
	if len(successMethods) < 300 {
		t.Errorf("succeeded methods = %d, want >= 300 of %d", len(successMethods), len(methods))
	}
}
