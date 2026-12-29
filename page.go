package kscapiadapter

import (
	"context"
	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// PageRequest limits a single read. A nil Limit uses the smaller of 50
// and the configured maximum. An explicit limit must be positive.
type PageRequest struct {
	Offset int  `json:"offset,omitempty"`
	Limit  *int `json:"limit,omitempty"`
}

func (q PageRequest) size(c *Client) (int, error) {
	if c == nil {
		return 0, configError("client is required", nil)
	}
	if q.Offset < 0 || q.Offset > 2147483647 {
		return 0, apiError(ErrInvalidRequest, "invalid offset", nil)
	}
	if q.Limit == nil {
		return min(defaultSearchLimit, c.limits.MaxRows), nil
	}
	if *q.Limit < 1 || *q.Limit > min(maximumSearchLimit, c.limits.MaxRows) {
		return 0, apiError(ErrInvalidRequest, "limit exceeds the allowed range", nil)
	}
	return *q.Limit, nil
}

// ListPage represents the range starting at the requested offset. Repeating
// a query opens a new collection whose membership can change between calls.
type ListPage[T any] struct {
	Items      []T         `json:"items"`
	Returned   int         `json:"returned"`
	Total      int         `json:"total"`
	NextOffset *int        `json:"next_offset,omitempty"`
	HasMore    bool        `json:"has_more"`
	Coverage   Coverage    `json:"coverage"`
	Warnings   []ErrorCode `json:"warnings,omitempty"`
}

func listPage[T any](items []T, offset int, window kscapi.RecordWindow) ListPage[T] {
	p := ListPage[T]{Items: items, Returned: len(items), Total: window.Total, Coverage: CoverageComplete}
	if next := offset + len(items); next < window.Total {
		p.HasMore = true
		p.NextOffset = &next
		p.Coverage = CoverageTruncated
	}
	if window.CleanupErr != nil {
		p.Warnings = []ErrorCode{ErrCleanupFailed}
	}
	return p
}

func (c *Client) groupForRead(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace, op Operation, group GroupRef) (int, error) {
	intent := Intent{Operation: op, Impact: ImpactRead, TargetGeneration: c.generation, RequestedGroup: new(group)}
	if err := c.authorize(ctx, intent); err != nil {
		return 0, err
	}
	id, err := c.resolveGroupID(ctx, b, tr.ID, group)
	if err != nil {
		return 0, err
	}
	intent.RequestedGroup = new(group)
	intent.ResolvedGroupID = new(id)
	if err := c.authorize(ctx, intent); err != nil {
		return 0, err
	}
	if group.IsChild() {
		if _, err = c.native.GetGroupInfo(ctx, b, tr.ID, id); err != nil {
			return 0, err
		}
	}
	return id, nil
}

func (c *Client) observedGroup(ctx context.Context, op Operation, id int) (*GroupRef, error) {
	if id < 0 {
		return nil, kscapi.ErrMalformedResponse
	}
	if err := c.authorize(ctx, Intent{Operation: op, Impact: ImpactRead, TargetGeneration: c.generation, ResolvedGroupID: new(id)}); err != nil {
		return nil, err
	}
	var ref GroupRef
	var err error
	if id == 0 {
		ref, err = encodeGroupRootRef(c.key, c.generation, RoleManaged)
	} else {
		ref, err = encodeGroupChildRef(c.key, c.generation, id)
	}
	return &ref, err
}
