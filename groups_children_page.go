package kscapiadapter

import (
	"context"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

const maxGroupChildrenOffset = 99999

// GroupChildrenPageRequest selects a bounded window of direct child groups.
// A nil Limit selects min(100, max_rows); Offset must be between 0 and 99999.
type GroupChildrenPageRequest struct {
	Offset int  `json:"offset"`
	Limit  *int `json:"limit,omitempty"`
}

// ChildrenPage returns one ordered window of the direct child groups under
// parentRef. A new KSC result set is read for each call.
func (g *Groups) ChildrenPage(ctx context.Context, parentRef GroupRef, request GroupChildrenPageRequest) (page GroupChildrenPage, resultErr error) {
	c, err := g.requireClient()
	if err != nil {
		return GroupChildrenPage{}, err
	}
	if ctx == nil {
		return GroupChildrenPage{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	page = GroupChildrenPage{Items: make([]GroupView, 0), Offset: request.Offset, Coverage: CoverageUnknown}
	defer func() {
		page.Warnings = completeRead(trace, page.Coverage, len(page.Items), resultErr, page.Warnings)
	}()

	limit, err := groupChildrenPageSize(c, request)
	if err != nil {
		return page, err
	}
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return page, err
	}
	defer finish()

	if err := c.authorize(opCtx, Intent{Operation: OpListGroupChildren, Impact: ImpactRead, TargetGeneration: c.generation}); err != nil {
		return page, err
	}
	budget := c.budget()
	parentID, err := c.resolveGroupID(opCtx, budget, trace.ID, parentRef)
	if err != nil {
		return page, err
	}
	if err := c.authorize(opCtx, Intent{Operation: OpListGroupChildren, Impact: ImpactRead, TargetGeneration: c.generation, RequestedGroup: new(parentRef), ResolvedGroupID: new(parentID)}); err != nil {
		return page, err
	}

	res, err := c.native.FindChildGroupsPage(opCtx, budget, trace.ID, parentID, request.Offset, limit, 60)
	if res.CleanupErr != nil {
		page.Warnings = append(page.Warnings, Warning{Code: ErrCleanupFailed, Title: "KSC iterator cleanup could not be confirmed"})
	}
	if err != nil {
		return page, upstreamError("could not list child groups", err)
	}
	for _, row := range res.Rows {
		if row.ID <= 0 || row.ParentID != parentID {
			return page, upstreamError("could not verify child group parent", kscapi.ErrMalformedResponse)
		}
		childID := row.ID
		if err := c.authorize(opCtx, Intent{Operation: OpListGroupChildren, Impact: ImpactRead, TargetGeneration: c.generation, RequestedGroup: new(parentRef), ResolvedGroupID: &childID}); err != nil {
			return page, err
		}
	}

	items := make([]GroupView, 0, len(res.Rows))
	for _, row := range res.Rows {
		view, err := c.buildGroupView(row, &parentRef)
		if err != nil {
			return page, err
		}
		items = append(items, view)
	}
	page.Items = items
	hasMore := res.HasMore
	page.HasMore = &hasMore
	page.Coverage = CoverageComplete
	if hasMore {
		page.Coverage = CoverageTruncated
		nextOffset := request.Offset + len(items)
		if nextOffset <= maxGroupChildrenOffset {
			page.NextOffset = &nextOffset
		}
	}
	return page, nil
}

func groupChildrenPageSize(c *Client, request GroupChildrenPageRequest) (int, error) {
	if request.Offset < 0 || request.Offset > maxGroupChildrenOffset {
		return 0, apiError(ErrInvalidRequest, "group children offset is outside the allowed range", nil)
	}
	maxLimit := min(100, c.limits.MaxRows)
	if maxLimit < 1 {
		return 0, configError("group child row limit must be positive", nil)
	}
	limit := maxLimit
	if request.Limit != nil {
		if *request.Limit < 1 || *request.Limit > maxLimit {
			return 0, apiError(ErrInvalidRequest, "group children limit exceeds the allowed range", nil)
		}
		limit = *request.Limit
	}
	return min(limit, maxGroupChildrenOffset+1-request.Offset), nil
}
