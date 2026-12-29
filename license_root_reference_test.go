package kscapiadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestAssignedHostsUseLiveRootIDsForGroupReferences(t *testing.T) {
	const serial = "root-reference-license"
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch call.Method {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "license-root-session")
		case "/api/v1.0/Session.EndSession", "/api/v1.0/GroupSyncIterator.ReleaseIterator":
			licenseRootWrite(t, w, `{}`)
		case "/api/v1.0/HostGroup.GroupIdGroups":
			licenseRootWrite(t, w, `{"PxgRetVal":20}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			licenseRootWrite(t, w, `{"PxgRetVal":21}`)
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			kscapitest.WriteGroupInfo(t, w, call, "Root")
		case "/api/v1.0/LicenseKeys.EnumKeys":
			licenseRootWrite(t, w, `{"wstrIterator":"license-iter","lKeyCount":1}`)
		case "/api/v1.0/LicenseKeys.AcquireKeyHosts":
			licenseRootWrite(t, w, `{"wstrIterator":"host-iter","lKeyCount":2}`)
		case "/api/v1.0/GroupSyncIterator.GetNextItems":
			var request struct {
				Iterator string `json:"szwIterator"`
			}
			if err := json.Unmarshal(call.Body, &request); err != nil {
				t.Errorf("decode iterator request: %v", err)
				return
			}
			if request.Iterator == "license-iter" {
				licenseRootWrite(t, w, `{"PxgRetVal":1,"bEOF":true,"pData":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"KLLIC_PROD_NAME":"Product","KLLIC_SERIAL":"root-reference-license"}}]}}`)
				return
			}
			licenseRootWrite(t, w, `{"PxgRetVal":2,"bEOF":true,"pData":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"KLLICSRV_HOSTNAME":"managed-host","KLLICSRV_HOST_GRPID":"20","KLLICSRV_HOST_CURRENT":true}},{"type":"params","value":{"KLLICSRV_HOSTNAME":"unassigned-host","KLLICSRV_HOST_GRPID":"21","KLLICSRV_HOST_CURRENT":true}}]}}`)
		default:
			http.NotFound(w, r)
		}
	})
	key, err := NewReferenceKey(bytes.Repeat([]byte{0x61}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	var resolved []int
	client, err := NewClient(Config{
		Endpoint: peer.Endpoint(), TargetGeneration: "license-root-generation", ReferenceKey: key,
		RootCAs: peer.CertPool(),
		Credentials: func(context.Context) (Credentials, error) {
			return PasswordCredentials("reader", "pw"), nil
		},
		Authorize: func(_ context.Context, intent Intent) error {
			if intent.Operation == OpGetGroup && intent.ResolvedGroupID != nil {
				resolved = append(resolved, *intent.ResolvedGroupID)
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
	roots, err := client.Groups().Roots(t.Context())
	if err != nil {
		t.Fatalf("Roots: %v", err)
	}
	ref, err := client.licenseHostSelector(0, serial)
	if err != nil {
		t.Fatalf("licenseHostSelector: %v", err)
	}
	page, err := client.Licensing().AssignedHosts(t.Context(), ref, PageRequest{})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("AssignedHosts = %+v, %v", page, err)
	}
	want := []GroupRef{roots.Items[0].Ref, roots.Items[1].Ref}
	for i, item := range page.Items {
		if item.GroupRef != want[i] {
			t.Errorf("assigned host group ref %d = %v, want %v", i, item.GroupRef, want[i])
		}
	}
	if !slices.Equal(resolved, []int{20, 21, 20, 21}) {
		t.Errorf("resolved group checks = %v, want pre-read and post-read checks for both groups", resolved)
	}
	if got := countLicenseRootCalls(peer.Calls(), "/api/v1.0/HostGroup.GroupIdGroups") - 1; got != 1 {
		t.Errorf("managed root lookups after Roots = %d, want one per AssignedHosts operation", got)
	}
	if got := countLicenseRootCalls(peer.Calls(), "/api/v1.0/HostGroup.GroupIdUnassigned") - 1; got != 1 {
		t.Errorf("unassigned root lookups after Roots = %d, want one per AssignedHosts operation", got)
	}
}

func licenseRootWrite(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := io.WriteString(w, body); err != nil {
		t.Errorf("write response: %v", err)
	}
}

func countLicenseRootCalls(calls []kscapitest.Call, method string) int {
	count := 0
	for _, call := range calls {
		if call.Method == method {
			count++
		}
	}
	return count
}
