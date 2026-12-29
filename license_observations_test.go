package kscapiadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestAssignedHostsChecksReadAndResolvedGroupAuthorization(t *testing.T) {
	const serial = "synthetic-control-value"
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch r.URL.Path {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "license-scope-session")
		case "/api/v1.0/Session.EndSession":
			licenseTestWrite(t, w, `{}`)
		case "/api/v1.0/HostGroup.GroupIdGroups":
			licenseTestWrite(t, w, `{"PxgRetVal":0}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			licenseTestWrite(t, w, `{"PxgRetVal":1}`)
		case "/api/v1.0/LicenseKeys.EnumKeys":
			licenseTestWrite(t, w, `{"wstrIterator":"license-iter","lKeyCount":1}`)
		case "/api/v1.0/LicenseKeys.AcquireKeyHosts":
			var request struct {
				InData map[string]string `json:"pInData"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil || request.InData["KLLIC_SERIAL"] != serial {
				t.Error("AcquireKeyHosts did not receive the selected lookup value")
			}
			licenseTestWrite(t, w, `{"wstrIterator":"host-iter","lKeyCount":1}`)
		case "/api/v1.0/GroupSyncIterator.GetNextItems":
			var request struct {
				Iterator string `json:"szwIterator"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode iterator request: %v", err)
			}
			if request.Iterator == "license-iter" {
				licenseTestWrite(t, w, `{"PxgRetVal":1,"bEOF":true,"pData":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"KLLIC_PROD_NAME":"Product","KLLIC_SERIAL":"synthetic-control-value"}}]}}`)
				return
			}
			licenseTestWrite(t, w, `{"PxgRetVal":1,"bEOF":true,"pData":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"KLLICSRV_HOSTNAME":"host-id","KLLICSRV_HOST_GRPID":"7","KLLICSRV_HOST_CURRENT":true}}]}}`)
		case "/api/v1.0/GroupSyncIterator.ReleaseIterator":
			licenseTestWrite(t, w, `{}`)
		default:
			http.NotFound(w, r)
		}
	})
	key, err := NewReferenceKey(bytes.Repeat([]byte{0x49}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	var denyInitialRead atomic.Bool
	var checkedGroup atomic.Bool
	client, err := NewClient(Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "license-scope-generation", ReferenceKey: key,
		RootCAs: peer.CertPool(),
		Credentials: func(context.Context) (Credentials, error) {
			return PasswordCredentials("reader", "synthetic-password"), nil
		},
		Authorize: func(_ context.Context, intent Intent) error {
			if intent.ResolvedGroupID != nil {
				if intent.Operation == OpGetGroup && *intent.ResolvedGroupID == 7 {
					checkedGroup.Store(true)
					return ErrPolicyDenied
				}
			}
			if denyInitialRead.Load() {
				return ErrPolicyDenied
			}
			return nil
		},
		Limits: Limits{Timeout: 5 * time.Second, CleanupTimeout: time.Second},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() {
		if err := client.Close(context.Background()); err != nil {
			t.Errorf("Client.Close: %v", err)
		}
	})
	ref, err := client.licenseHostSelector(0, serial)
	if err != nil {
		t.Fatalf("licenseHostSelector: %v", err)
	}

	denyInitialRead.Store(true)
	if _, err := client.Licensing().AssignedHosts(context.Background(), ref, PageRequest{}); err == nil {
		t.Fatal("denied license read succeeded")
	} else {
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != ErrForbidden {
			t.Fatalf("initial denial = %v, want forbidden", err)
		}
	}
	if len(peer.Calls()) != 0 {
		t.Fatal("denied license read reached KSC")
	}
	denyInitialRead.Store(false)

	if _, err := client.Licensing().AssignedHosts(context.Background(), ref, PageRequest{}); err == nil {
		t.Fatal("resolved group denial returned host assignments")
	} else {
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != ErrNotFound {
			t.Fatalf("resolved group denial = %v, want not_found", err)
		}
		if strings.Contains(err.Error(), serial) {
			t.Fatal("resolved group denial exposed lookup data")
		}
	}
	if !checkedGroup.Load() {
		t.Fatal("host group was not checked through the scoped read authorizer")
	}
	if got := countLicenseTestCalls(peer.Calls(), "/api/v1.0/LicenseKeys.AcquireKeyHosts"); got != 1 {
		t.Fatalf("AcquireKeyHosts calls = %d, want one", got)
	}
	if got := countLicenseTestCalls(peer.Calls(), "/api/v1.0/GroupSyncIterator.ReleaseIterator"); got != 2 {
		t.Fatalf("release calls = %d, want both iterators released", got)
	}
}

func TestAssignedHostsRejectsMissingClient(t *testing.T) {
	var licensing *Licensing
	if _, err := licensing.AssignedHosts(context.Background(), ResourceRef{}, PageRequest{}); err == nil {
		t.Fatal("nil Licensing receiver succeeded")
	} else {
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != ErrInvalidConfiguration {
			t.Fatalf("nil Licensing error = %v, want invalid configuration", err)
		}
	}
}

func licenseTestWrite(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := io.WriteString(w, body); err != nil {
		t.Errorf("write synthetic KSC response: %v", err)
	}
}

func countLicenseTestCalls(calls []kscapitest.Call, method string) int {
	count := 0
	for _, call := range calls {
		if call.Method == method {
			count++
		}
	}
	return count
}
