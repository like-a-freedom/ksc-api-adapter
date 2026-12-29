package kscapiadapter

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestMoveDestinationETagUsesNormalizedUnassignedRootBoundary(t *testing.T) {
	peer := kscapitest.NewPeer(t)
	peer.On(http.MethodPost, func(w http.ResponseWriter, r *http.Request, call kscapitest.Call) {
		switch r.URL.Path {
		case "/api/v1.0/Session.StartSession":
			kscapitest.WriteSession(t, w, "sess-move-root")
		case "/api/v1.0/Session.EndSession":
			writeGroupRootTestResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeGroupRootTestResponse(t, w, `{"PxgRetVal":20}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeGroupRootTestResponse(t, w, `{"PxgRetVal":21}`)
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			writeGroupRootTestResponse(t, w, `{"PxgRetVal":{"id":21,"name":"Unassigned devices","KLGRP_CHLDGRP_CNT":0,"KLGRP_CHLDHST_CNT":0}}`)
		default:
			http.NotFound(w, r)
		}
	})
	key, err := NewReferenceKey(bytes.Repeat([]byte{0x5a}, 32))
	if err != nil {
		t.Fatalf("NewReferenceKey: %v", err)
	}
	client, err := NewClient(Config{
		Endpoint:         peer.Endpoint(),
		TargetGeneration: "move-root-test",
		ReferenceKey:     key,
		RootCAs:          peer.CertPool(),
		Credentials: func(context.Context) (Credentials, error) {
			return PasswordCredentials("reader", "pw"), nil
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer func() {
		if err := client.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	ref, err := encodeGroupRootRef(key, "move-root-test", RoleUnassigned)
	if err != nil {
		t.Fatalf("encodeGroupRootRef: %v", err)
	}
	view, err := client.Groups().Get(t.Context(), ref)
	if err != nil {
		t.Fatalf("Get unassigned root: %v", err)
	}
	if err := client.checkMoveDestination(t.Context(), client.budget(), [16]byte{}, 21, view.ETag); err != nil {
		t.Fatalf("verify unchanged unassigned root ETag: %v", err)
	}
	stale, err := GroupFingerprintETag(normalizedRootGroupParentID, "Changed elsewhere")
	if err != nil {
		t.Fatalf("GroupFingerprintETag: %v", err)
	}
	err = client.checkMoveDestination(t.Context(), client.budget(), [16]byte{}, 21, stale.HeaderValue())
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != ErrPreconditionFailed {
		t.Fatalf("stale unassigned root ETag error = %v, want precondition_failed", err)
	}
	if got := countGroupRootTestCalls(peer.Calls(), "/HostGroup.MoveHostsToGroup"); got != 0 {
		t.Errorf("destination ETag verification made %d live move calls, want none", got)
	}
}

func writeGroupRootTestResponse(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := io.WriteString(w, body); err != nil {
		t.Errorf("write response: %v", err)
	}
}

func countGroupRootTestCalls(calls []kscapitest.Call, suffix string) int {
	count := 0
	for _, call := range calls {
		if strings.HasSuffix(call.Method, suffix) {
			count++
		}
	}
	return count
}
