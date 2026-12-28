package kscapiadapter_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

// coverageShapes are candidate PxgRetVal payloads. Driving every facade method
// once per shape exercises both the decode-success conversions and the
// decode-error handling of the native operations behind the facades.
var coverageShapes = []json.RawMessage{
	json.RawMessage(`1`),
	json.RawMessage(`"coverage-probe"`),
	json.RawMessage(`true`),
	json.RawMessage(`{}`),
	json.RawMessage(`[]`),
	json.RawMessage(`{"id":1,"name":"coverage","nId":1,"strId":"1","bEnabled":true,"vecItems":[]}`),
	json.RawMessage(`{"type":"params","value":{"id":1,"name":"coverage"}}`),
	json.RawMessage(`0`),
}

type coveragePeer struct {
	shape atomic.Int64
}

func mustJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return `{}`
	}
	return string(raw)
}

func (p *coveragePeer) handler(t *testing.T) kscapitest.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch r.URL.Path {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "sess-coverage")
		case "/api/v1.0/Session.EndSession":
			writeResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeResponse(t, w, `{"PxgRetVal":1}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeResponse(t, w, `{"PxgRetVal":55}`)
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			var req struct {
				ID         int      `json:"nGroupId"`
				Attributes []string `json:"pArrAttributes"`
			}
			_ = json.Unmarshal(call.Body, &req)
			params := map[string]any{"id": req.ID, "name": "root"}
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
			writeResponse(t, w, `{"PxgRetVal":`+mustJSON(params)+`}`)
		case "/api/v1.0/HostGroup.GetHostInfo":
			writeResponse(t, w, `{"PxgRetVal":{"KLHST_WKS_HOSTNAME":"coverage-host","KLHST_INSTANCEID":"coverage-instance","KLHST_WKS_GROUPID":55,"KLVSRV_ID":0}}`)
		case "/api/v1.0/HostGroup.FindHosts":
			writeResponse(t, w, `{"PxgRetVal":1,"strAccessor":"accessor-coverage"}`)
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			var req struct {
				Start int `json:"nStart"`
				Count int `json:"nCount"`
			}
			_ = json.Unmarshal(call.Body, &req)
			rows := []map[string]any{}
			if req.Start == 0 {
				rows = append(rows, map[string]any{
					"KLHST_WKS_HOSTNAME": "coverage-host",
					"KLHST_INSTANCEID":   "coverage-instance",
					"KLHST_WKS_GROUPID":  55,
					"KLVSRV_ID":          0,
				})
			}
			kscapitest.WriteChunk(t, w, rows)
		case "/api/v1.0/ChunkAccessor.Release":
			writeResponse(t, w, `{}`)
		default:
			idx := p.shape.Load()
			val := coverageShapes[idx%int64(len(coverageShapes))]
			writeResponse(t, w, `{"PxgRetVal":`+string(val)+`,"strAccessor":"accessor-coverage"}`)
		}
	}
}

func newCoverageClient(t *testing.T, cp *coveragePeer) (*adapter.Client, *kscapitest.Peer) {
	t.Helper()
	key, err := adapter.NewReferenceKey(bytes.Repeat([]byte{0x43}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, cp.handler(t))
	client, err := adapter.NewClient(adapter.Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "coverage-generation", ReferenceKey: key,
		RootCAs: peer.CertPool(), ServiceMode: true, Authorize: allowAllIntents,
		Limits: adapter.Limits{Timeout: 5 * time.Second, CleanupTimeout: time.Second},
		Credentials: func(context.Context) (adapter.Credentials, error) {
			return adapter.PasswordCredentials("coverage-user", "pw"), nil
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client, peer
}

type coverageRefs struct {
	group  adapter.GroupRef
	device adapter.DeviceRef
}

func mintCoverageRefs(t *testing.T, c *adapter.Client) coverageRefs {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	page, err := c.Groups().Roots(ctx)
	if err != nil || len(page.Items) == 0 {
		t.Fatalf("Roots for coverage refs: err=%v items=%d", err, len(page.Items))
	}
	refs := coverageRefs{group: page.Items[len(page.Items)-1].Ref}
	devPage, err := c.Devices().Search(ctx, adapter.DeviceQuery{
		Group: refs.group, Fields: []adapter.DeviceField{adapter.DisplayName}, Limit: 1,
	})
	if err != nil || len(devPage.Items) == 0 {
		t.Fatalf("Search for coverage refs: err=%v items=%d page=%+v", err, len(devPage.Items), devPage)
	}
	if devPage.Items[0].Ref == nil {
		t.Fatal("Search returned a device without a reference")
	}
	refs.device = *devPage.Items[0].Ref
	return refs
}

var (
	errorType             = reflect.TypeOf((*error)(nil)).Elem()
	coverageGroupRefType  = reflect.TypeOf(adapter.GroupRef{})
	coverageDeviceRefType = reflect.TypeOf(adapter.DeviceRef{})
	coverageContextType   = reflect.TypeOf((*context.Context)(nil)).Elem()
	coverageRawMsgType    = reflect.TypeOf(json.RawMessage{})
)

// fillCoverageValue builds a plausible non-zero argument of the given type so
// facade validation passes and the call reaches the native transport.
func fillCoverageValue(typ reflect.Type, refs coverageRefs, ctx context.Context, depth int) reflect.Value {
	if typ == coverageGroupRefType {
		return reflect.ValueOf(refs.group)
	}
	if typ == coverageDeviceRefType {
		return reflect.ValueOf(refs.device)
	}
	if typ == coverageRawMsgType {
		return reflect.ValueOf(json.RawMessage(`{"coverage":1}`))
	}
	if typ.Implements(coverageContextType) {
		return reflect.ValueOf(ctx)
	}
	if depth > 4 {
		return reflect.Zero(typ)
	}
	switch typ.Kind() {
	case reflect.String:
		v := reflect.New(typ).Elem()
		v.SetString("coverage-probe")
		return v
	case reflect.Bool:
		v := reflect.New(typ).Elem()
		v.SetBool(true)
		return v
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v := reflect.New(typ).Elem()
		v.SetInt(1)
		return v
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v := reflect.New(typ).Elem()
		v.SetUint(1)
		return v
	case reflect.Float32, reflect.Float64:
		v := reflect.New(typ).Elem()
		v.SetFloat(1)
		return v
	case reflect.Slice:
		if typ.Elem().Kind() == reflect.Uint8 {
			return reflect.ValueOf([]byte("coverage")).Convert(typ)
		}
		v := reflect.MakeSlice(typ, 1, 1)
		v.Index(0).Set(fillCoverageValue(typ.Elem(), refs, ctx, depth+1))
		return v
	case reflect.Map:
		v := reflect.MakeMapWithSize(typ, 1)
		v.SetMapIndex(fillCoverageValue(typ.Key(), refs, ctx, depth+1), fillCoverageValue(typ.Elem(), refs, ctx, depth+1))
		return v
	case reflect.Pointer:
		v := reflect.New(typ.Elem())
		v.Elem().Set(fillCoverageValue(typ.Elem(), refs, ctx, depth+1))
		return v
	case reflect.Struct:
		v := reflect.New(typ).Elem()
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			if field.PkgPath != "" { // unexported
				continue
			}
			v.Field(i).Set(fillCoverageValue(field.Type, refs, ctx, depth+1))
		}
		return v
	case reflect.Func:
		fn := reflect.MakeFunc(typ, func(args []reflect.Value) []reflect.Value {
			outs := make([]reflect.Value, typ.NumOut())
			for i := range outs {
				outs[i] = reflect.Zero(typ.Out(i))
			}
			return outs
		})
		return fn
	default:
		return reflect.Zero(typ)
	}
}

var coveragePanics []string

var coverageSuccesses = map[string]bool{}

func callCoverageMethod(t *testing.T, recv reflect.Value, method reflect.Method, refs coverageRefs) (ok bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			coveragePanics = append(coveragePanics, method.Name+": "+fmt.Sprint(r))
			ok = false
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	mt := method.Type
	args := make([]reflect.Value, 0, mt.NumIn())
	for i := 1; i < mt.NumIn(); i++ { // skip receiver
		in := mt.In(i)
		if mt.IsVariadic() && i == mt.NumIn()-1 {
			args = append(args, fillCoverageValue(in.Elem(), refs, ctx, 0))
			continue
		}
		args = append(args, fillCoverageValue(in, refs, ctx, 0))
	}
	outs := recv.MethodByName(method.Name).Call(args)
	if len(outs) == 0 {
		return true
	}
	last := outs[len(outs)-1]
	if last.Type().Implements(errorType) {
		return last.IsNil()
	}
	return true
}

// TestFacadeCoverageDrive calls every exported facade method against the fake
// peer once per response shape. Errors are expected and ignored: the drive
// exists to execute facade and native-operation code paths end to end.
func TestFacadeCoverageDrive(t *testing.T) {
	cp := &coveragePeer{}
	client, _ := newCoverageClient(t, cp)
	defer closeAdapterClient(t, client)

	refs := mintCoverageRefs(t, client)
	coveragePanics = nil
	coverageSuccesses = map[string]bool{}
	facades := []any{
		client.Groups(), client.Devices(), client.Tags(), client.Discovery(),
		client.Inventory(), client.Tasks(), client.Policies(), client.Events(),
		client.Incidents(), client.Reports(), client.Delivery(), client.Licensing(),
		client.Access(), client.Topology(), client.Server(), client.AppControl(),
		client.Mobile(),
	}

	for shapeIdx := range coverageShapes {
		cp.shape.Store(int64(shapeIdx))
		for _, facade := range facades {
			recv := reflect.ValueOf(facade)
			typ := recv.Type()
			for i := 0; i < typ.NumMethod(); i++ {
				method := typ.Method(i)
				if strings.HasPrefix(method.Name, "String") || strings.HasPrefix(method.Name, "GoString") {
					continue
				}
				if callCoverageMethod(t, recv, method, refs) {
					coverageSuccesses[typ.String()+"."+method.Name] = true
				}
			}
		}
	}
	t.Logf("facade panics total=%d succeeded=%d", len(coveragePanics), len(coverageSuccesses))
	if len(coveragePanics) != 0 {
		t.Fatalf("facade methods panicked (%d): %v", len(coveragePanics), coveragePanics[:min(len(coveragePanics), 10)])
	}
	// At least 300 distinct facade methods must succeed in at least one shape
	// round; fewer means the transport or decode contract regressed.
	if len(coverageSuccesses) < 300 {
		t.Errorf("succeeded facade methods = %d, want >= 300", len(coverageSuccesses))
	}
}

// TestClientAccessorsCoverageDrive exercises the small client accessors and
// reference resolution helpers that the facade drive does not reach.
func TestClientAccessorsCoverageDrive(t *testing.T) {
	cp := &coveragePeer{}
	client, _ := newCoverageClient(t, cp)
	defer closeAdapterClient(t, client)

	if got := client.TargetGeneration(); got != "coverage-generation" {
		t.Errorf("TargetGeneration = %q", got)
	}
	if got := client.OperationTimeout(); got != 5*time.Second {
		t.Errorf("OperationTimeout = %v", got)
	}
	_ = client.AuditSink()
	_ = client.Descriptors()
	_ = client.String()
	_ = client.GoString()

	refs := mintCoverageRefs(t, client)
	if _, ok := client.VerifyGroupRef(refs.group.String()); !ok {
		t.Error("VerifyGroupRef(valid) = false")
	}
	if _, ok := client.VerifyGroupRef("grp_1_invalid"); ok {
		t.Error("VerifyGroupRef(invalid) = true")
	}
	if _, ok := client.ResolveGroupID(refs.group.String()); !ok {
		t.Error("ResolveGroupID(valid) = false")
	}
	if _, ok := client.ResolveGroupID("invalid"); ok {
		t.Error("ResolveGroupID(invalid) = true")
	}
	if _, ok := client.VerifyDeviceRef(refs.device.String()); !ok {
		t.Error("VerifyDeviceRef(valid) = false")
	}
	if _, ok := client.VerifyDeviceRef("dev_1_invalid"); ok {
		t.Error("VerifyDeviceRef(invalid) = true")
	}
	if _, ok := client.ResolveDeviceID(refs.device.String()); !ok {
		t.Error("ResolveDeviceID(valid) = false")
	}
	if _, ok := client.ResolveDeviceID("invalid"); ok {
		t.Error("ResolveDeviceID(invalid) = true")
	}
}
