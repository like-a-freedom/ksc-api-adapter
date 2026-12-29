package kscapiadapter_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapitest"
)

func TestGroupsChildrenAuthorizesEveryChildBeforeReturningAny(t *testing.T) {
	var resolved []int
	authorize := func(_ context.Context, intent adapter.Intent) error {
		if intent.Operation == adapter.OpListGroupChildren && intent.ResolvedGroupID != nil {
			resolved = append(resolved, *intent.ResolvedGroupID)
			if *intent.ResolvedGroupID == 31 {
				return errors.New("child access revoked")
			}
		}
		return nil
	}
	c, _ := newWorkflowClient(t, workflowKey(t), authorize, func(w http.ResponseWriter, _ *http.Request, call kscapitest.Call) bool {
		switch call.Method {
		case "/api/v1.0/HostGroup.GroupIdGroups":
			writeResponse(t, w, `{"PxgRetVal":20}`)
		case "/api/v1.0/HostGroup.GroupIdUnassigned":
			writeResponse(t, w, `{"PxgRetVal":21}`)
		case "/api/v1.0/HostGroup.FindGroups":
			writeResponse(t, w, `{"PxgRetVal":2,"strAccessor":"children"}`)
		case "/api/v1.0/ChunkAccessor.GetItemsChunk":
			writeResponse(t, w, `{"PxgRetVal":2,"pChunk":{"KLCSP_ITERATOR_ARRAY":[{"type":"params","value":{"id":30,"parentId":20,"name":"Visible child"}},{"type":"params","value":{"id":31,"parentId":20,"name":"Revoked child"}}]}}`)
		case "/api/v1.0/ChunkAccessor.Release":
			writeResponse(t, w, `{}`)
		case "/api/v1.0/HostGroup.GetGroupInfoEx":
			kscapitest.WriteGroupInfo(t, w, call, "Managed root")
		default:
			return false
		}
		return true
	})
	defer closeAdapterClient(t, c)

	roots, err := c.Groups().Roots(t.Context())
	if err != nil {
		t.Fatalf("Roots: %v", err)
	}
	page, err := c.Groups().Children(t.Context(), roots.Items[0].Ref)
	if !isWorkflowCode(err, adapter.ErrNotFound) {
		t.Fatalf("Children error = %v, want concealed authorization denial", err)
	}
	if len(page.Items) != 0 {
		t.Fatalf("Children returned %d names after a child access denial: %+v", len(page.Items), page.Items)
	}
	if !slices.Equal(resolved, []int{20, 30, 31}) {
		t.Fatalf("authorized group IDs = %v, want parent and both child IDs in order", resolved)
	}
}
