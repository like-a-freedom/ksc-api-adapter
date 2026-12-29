package kscapiadapter

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

const normalizedRootGroupParentID = -1

func (g *Groups) requireClient() (*Client, error) {
	if g == nil || g.client == nil {
		return nil, configError("group operations require a configured client", nil)
	}
	return g.client, nil
}

func (c *Client) resolveGroupID(ctx context.Context, budget *kscapi.Budget, traceID [16]byte, ref GroupRef) (int, error) {
	role, childID, isChild, err := decodeGroupRef(c.key, c.generation, ref)
	if err != nil {
		return 0, err
	}
	if isChild {
		return childID, nil
	}
	var id int
	if role == RoleManaged {
		id, err = c.native.GroupIdGroups(ctx, budget, traceID)
		if err != nil {
			return 0, upstreamError("could not resolve managed group", err)
		}
	} else {
		id, err = c.native.GroupIdUnassigned(ctx, budget, traceID)
		if err != nil {
			return 0, upstreamError("could not resolve unassigned group", err)
		}
	}
	if ref.hasRootID && ref.rootID != id {
		return 0, apiError(ErrNotFound, "requested group is unavailable", nil)
	}
	return id, nil
}

func (c *Client) readGroupRootIDs(ctx context.Context, budget *kscapi.Budget, traceID [16]byte, knownRole RootRole, knownID *int) (groupRootIDs, error) {
	var roots groupRootIDs
	if knownID != nil && knownRole == RoleManaged {
		roots.managed = *knownID
	} else {
		id, err := c.native.GroupIdGroups(ctx, budget, traceID)
		if err != nil {
			return groupRootIDs{}, upstreamError("could not resolve managed group", err)
		}
		roots.managed = id
	}
	if knownID != nil && knownRole == RoleUnassigned {
		roots.unassigned = *knownID
	} else {
		id, err := c.native.GroupIdUnassigned(ctx, budget, traceID)
		if err != nil {
			return groupRootIDs{}, upstreamError("could not resolve unassigned group", err)
		}
		roots.unassigned = id
	}
	if !roots.valid() {
		return groupRootIDs{}, apiError(ErrUpstreamError, "KSC returned contradictory group roles", nil)
	}
	return roots, nil
}

func (c *Client) buildRootGroupView(ref GroupRef, det kscapi.GroupDetails) (GroupView, error) {
	etag, err := GroupFingerprintETag(normalizedRootGroupParentID, det.Name)
	if err != nil {
		return GroupView{}, apiError(ErrInternalError, "could not compute group ETag", err)
	}
	return GroupView{
		Ref:             ref,
		Name:            det.Name,
		ChildGroupCount: det.ChildGroupCount,
		ChildHostCount:  det.ChildHostCount,
		CreatedAt:       det.CreationDate,
		UpdatedAt:       det.LastUpdate,
		ETag:            etag.HeaderValue(),
	}, nil
}

func (c *Client) nativeRootRole(ctx context.Context, budget *kscapi.Budget, traceID [16]byte, groupID int) (RootRole, bool, error) {
	managedID, err := c.native.GroupIdGroups(ctx, budget, traceID)
	if err != nil {
		return "", false, upstreamError("could not resolve managed group", err)
	}
	unassignedID, err := c.native.GroupIdUnassigned(ctx, budget, traceID)
	if err != nil {
		return "", false, upstreamError("could not resolve unassigned group", err)
	}
	if managedID == unassignedID {
		return "", false, apiError(ErrUpstreamError, "KSC returned contradictory group roles", nil)
	}
	if groupID == managedID {
		return RoleManaged, true, nil
	}
	if groupID == unassignedID {
		return RoleUnassigned, true, nil
	}
	return "", false, nil
}

func (c *Client) groupParentRef(ctx context.Context, budget *kscapi.Budget, traceID [16]byte, parentID int) (*GroupRef, error) {
	if parentID < 0 {
		return nil, nil
	}
	role, isRoot, err := c.nativeRootRole(ctx, budget, traceID, parentID)
	if err != nil {
		return nil, err
	}
	if isRoot {
		ref, err := encodeGroupRootRefForID(c.key, c.generation, role, parentID)
		if err != nil {
			return nil, apiError(ErrInternalError, "could not encode parent reference", err)
		}
		return &ref, nil
	}
	ref, err := encodeGroupChildRef(c.key, c.generation, parentID)
	if err != nil {
		return nil, apiError(ErrInternalError, "could not encode parent reference", err)
	}
	return &ref, nil
}

func (c *Client) buildGroupView(det kscapi.GroupDetails, parentRef *GroupRef) (GroupView, error) {
	etag, err := GroupFingerprintETag(det.ParentID, det.Name)
	if err != nil {
		return GroupView{}, apiError(ErrInternalError, "could not compute group ETag", err)
	}
	view := GroupView{
		Name:            det.Name,
		ChildGroupCount: det.ChildGroupCount,
		ChildHostCount:  det.ChildHostCount,
		CreatedAt:       det.CreationDate,
		UpdatedAt:       det.LastUpdate,
		ETag:            etag.HeaderValue(),
	}
	ref, err := encodeGroupChildRef(c.key, c.generation, det.ID)
	if err != nil {
		return GroupView{}, apiError(ErrInternalError, "could not encode group reference", err)
	}
	view.Ref = ref
	if det.ParentID >= 0 {
		if parentRef == nil {
			return GroupView{}, apiError(ErrUpstreamError, "could not resolve group parent", kscapi.ErrMalformedResponse)
		}
		view.ParentRef = parentRef
	}
	return view, nil
}

// Get reads one group by root or child reference and returns its strong fp1: ETag.
func (g *Groups) Get(ctx context.Context, ref GroupRef) (view GroupView, resultErr error) {
	c, err := g.requireClient()
	if err != nil {
		return GroupView{}, err
	}
	if ctx == nil {
		return GroupView{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	defer func() { completeRead(trace, CoverageComplete, 1, resultErr, nil) }()

	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return GroupView{}, err
	}
	defer finish()

	if err := c.authorize(opCtx, Intent{Operation: OpGetGroup, Impact: ImpactRead, TargetGeneration: c.generation}); err != nil {
		return GroupView{}, err
	}
	budget := c.budget()
	_, _, isChild, err := decodeGroupRef(c.key, c.generation, ref)
	if err != nil {
		return GroupView{}, err
	}
	groupID, err := c.resolveGroupID(opCtx, budget, trace.ID, ref)
	if err != nil {
		return GroupView{}, err
	}
	if err := c.authorize(opCtx, Intent{Operation: OpGetGroup, Impact: ImpactRead, TargetGeneration: c.generation, ResolvedGroupID: &groupID}); err != nil {
		return GroupView{}, err
	}
	det, err := c.native.GetGroupDetails(opCtx, budget, trace.ID, groupID)
	if err != nil {
		return GroupView{}, upstreamError("could not read group", err)
	}
	if !isChild {
		view, err = c.buildRootGroupView(ref, det)
		return view, err
	}
	if det.ParentID < 0 {
		return GroupView{}, upstreamError("could not read group parent", kscapi.ErrMalformedResponse)
	}
	parentRef, err := c.groupParentRef(opCtx, budget, trace.ID, det.ParentID)
	if err != nil {
		return GroupView{}, err
	}
	view, err = c.buildGroupView(det, parentRef)
	if err != nil {
		return GroupView{}, err
	}
	return view, nil
}

// Children lists direct child groups under parentRef within client limits.
func (g *Groups) Children(ctx context.Context, parentRef GroupRef) (page GroupChildrenPage, resultErr error) {
	c, err := g.requireClient()
	if err != nil {
		return GroupChildrenPage{}, err
	}
	if ctx == nil {
		return GroupChildrenPage{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	defer func() {
		if page.Coverage == "" {
			page.Coverage = CoverageUnknown
		}
		page.Warnings = completeRead(trace, page.Coverage, len(page.Items), resultErr, page.Warnings)
	}()

	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return GroupChildrenPage{}, err
	}
	defer finish()

	if err := c.authorize(opCtx, Intent{Operation: OpListGroupChildren, Impact: ImpactRead, TargetGeneration: c.generation}); err != nil {
		return GroupChildrenPage{}, err
	}
	budget := c.budget()
	parentID, err := c.resolveGroupID(opCtx, budget, trace.ID, parentRef)
	if err != nil {
		return GroupChildrenPage{}, err
	}
	if err := c.authorize(opCtx, Intent{Operation: OpListGroupChildren, Impact: ImpactRead, TargetGeneration: c.generation, RequestedGroup: new(parentRef), ResolvedGroupID: new(parentID)}); err != nil {
		return GroupChildrenPage{}, err
	}

	res, err := c.native.FindChildGroups(opCtx, budget, trace.ID, parentID, c.limits.MaxRows, 60)
	if res.CleanupErr != nil {
		page.Warnings = append(page.Warnings, Warning{Code: ErrCleanupFailed, Title: "KSC iterator cleanup could not be confirmed"})
	}
	if err != nil {
		return page, upstreamError("could not list child groups", err)
	}
	items := make([]GroupView, 0, len(res.Rows))
	for _, row := range res.Rows {
		if row.ID <= 0 || row.ParentID != parentID {
			return GroupChildrenPage{}, upstreamError("could not verify child group parent", kscapi.ErrMalformedResponse)
		}
		childID := row.ID
		if err := c.authorize(opCtx, Intent{Operation: OpListGroupChildren, Impact: ImpactRead, TargetGeneration: c.generation, RequestedGroup: new(parentRef), ResolvedGroupID: &childID}); err != nil {
			return GroupChildrenPage{}, err
		}
	}
	for _, row := range res.Rows {
		view, err := c.buildGroupView(row, &parentRef)
		if err != nil {
			return GroupChildrenPage{}, err
		}
		items = append(items, view)
	}
	hasMore := !res.Exhausted
	page.Items = items
	page.Coverage = CoverageComplete
	if !res.Exhausted {
		page.Coverage = CoveragePartial
	}
	page.HasMore = &hasMore
	return page, nil
}

// Create creates a child group under input.ParentRef and rereads it to return a verified ETag.
func (g *Groups) Create(ctx context.Context, input CreateGroupInput) (out WriteOutcome[GroupView], resultErr error) {
	c, err := g.requireClient()
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if ctx == nil {
		return WriteOutcome[GroupView]{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	var refs []string
	defer func() {
		out.Race = coreWriteRace(out.Operation)
		c.auditWrite(ctx, trace, OpCreateGroup, refs, out.Outcome, out.Guarantee, resultErr)
	}()

	if err := c.authorize(ctx, Intent{Operation: OpCreateGroup, Impact: ImpactUpdate, TargetGeneration: c.generation}); err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if input.ParentRef.IsZero() || strings.TrimSpace(input.Name) == "" {
		return WriteOutcome[GroupView]{}, apiError(ErrInvalidRequest, "parent_ref and non-empty name are required", nil)
	}
	refs = []string{input.ParentRef.String()}
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	defer finish()

	budget := c.budget()
	parentID, err := c.resolveGroupID(opCtx, budget, trace.ID, input.ParentRef)
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if err := c.authorize(opCtx, Intent{Operation: OpCreateGroup, Impact: ImpactUpdate, TargetGeneration: c.generation, RequestedGroup: new(input.ParentRef), ResolvedGroupID: new(parentID)}); err != nil {
		return WriteOutcome[GroupView]{}, err
	}

	id, err := c.native.AddGroup(opCtx, budget, trace.ID, parentID, input.Name)
	if err != nil {
		if coreWriteUncertain(err) {
			return uncertainCoreWrite[GroupView](OpCreateGroup, "/v1/groups/"+input.ParentRef.String(), err)
		}
		return WriteOutcome[GroupView]{}, upstreamError("could not create group", err)
	}
	det, err := c.native.GetGroupDetails(opCtx, budget, trace.ID, id)
	if err != nil {
		return uncertainCoreWrite[GroupView](OpCreateGroup, "/v1/groups/"+input.ParentRef.String(), err)
	}
	if det.Name != input.Name || det.ParentID != parentID {
		return uncertainCoreWrite[GroupView](OpCreateGroup, "/v1/groups/"+input.ParentRef.String(), nil)
	}
	view, err := c.buildGroupView(det, &input.ParentRef)
	if err != nil {
		return uncertainCoreWrite[GroupView](OpCreateGroup, "/v1/groups/"+input.ParentRef.String(), err)
	}
	refs = append(refs, view.Ref.String())
	return WriteOutcome[GroupView]{
		Operation: OpCreateGroup,
		Outcome:   OutcomeSucceeded,
		Guarantee: GuaranteeVerified,
		ETag:      view.ETag,
		Resource:  &view,
	}, nil
}

// Update renames an existing child group after verifying opts.IfMatch when supplied.
func (g *Groups) Update(ctx context.Context, ref GroupRef, input UpdateGroupInput, opts WriteOptions) (out WriteOutcome[GroupView], resultErr error) {
	c, err := g.requireClient()
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if ctx == nil {
		return WriteOutcome[GroupView]{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	refs := []string{ref.String()}
	defer func() {
		out.Race = coreWriteRace(out.Operation)
		c.auditWrite(ctx, trace, OpUpdateGroup, refs, out.Outcome, out.Guarantee, resultErr)
	}()

	if err := c.authorize(ctx, Intent{Operation: OpUpdateGroup, Impact: ImpactUpdate, TargetGeneration: c.generation}); err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if err := c.requireWriteETag(OpUpdateGroup, opts.IfMatch); err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if ref.IsZero() || strings.TrimSpace(input.Name) == "" {
		return WriteOutcome[GroupView]{}, apiError(ErrInvalidRequest, "group ref and non-empty name are required", nil)
	}
	_, _, isChild, err := decodeGroupRef(c.key, c.generation, ref)
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if !isChild {
		return WriteOutcome[GroupView]{}, apiError(ErrConflict, "root groups cannot be renamed", nil)
	}
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	defer finish()

	budget := c.budget()
	groupID, err := c.resolveGroupID(opCtx, budget, trace.ID, ref)
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if err := c.authorize(opCtx, Intent{Operation: OpUpdateGroup, Impact: ImpactUpdate, TargetGeneration: c.generation, RequestedGroup: new(ref), ResolvedGroupID: new(groupID)}); err != nil {
		return WriteOutcome[GroupView]{}, err
	}

	before, err := c.native.GetGroupDetails(opCtx, budget, trace.ID, groupID)
	if err != nil {
		return WriteOutcome[GroupView]{}, upstreamError("could not read group before update", err)
	}
	if before.ParentID < 0 {
		return WriteOutcome[GroupView]{}, upstreamError("could not read group parent before update", kscapi.ErrMalformedResponse)
	}
	currentETag, err := GroupFingerprintETag(before.ParentID, before.Name)
	if err != nil {
		return WriteOutcome[GroupView]{}, apiError(ErrInternalError, "could not compute group ETag", err)
	}
	if !opts.IfMatch.IsZero() && !opts.IfMatch.Equal(currentETag) {
		return WriteOutcome[GroupView]{}, apiError(ErrPreconditionFailed, "group state changed since last read", nil)
	}
	parentRef, err := c.groupParentRef(opCtx, budget, trace.ID, before.ParentID)
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if err := c.native.UpdateGroup(opCtx, budget, trace.ID, groupID, input.Name); err != nil {
		if coreWriteUncertain(err) {
			return uncertainCoreWrite[GroupView](OpUpdateGroup, "/v1/groups/"+ref.String(), err)
		}
		return WriteOutcome[GroupView]{}, upstreamError("could not update group", err)
	}
	after, err := c.native.GetGroupDetails(opCtx, budget, trace.ID, groupID)
	if err != nil {
		return uncertainCoreWrite[GroupView](OpUpdateGroup, "/v1/groups/"+ref.String(), err)
	}
	if after.Name != input.Name || after.ParentID != before.ParentID {
		return uncertainCoreWrite[GroupView](OpUpdateGroup, "/v1/groups/"+ref.String(), nil)
	}
	view, err := c.buildGroupView(after, parentRef)
	if err != nil {
		return uncertainCoreWrite[GroupView](OpUpdateGroup, "/v1/groups/"+ref.String(), err)
	}
	view.Ref = ref
	return WriteOutcome[GroupView]{
		Operation: OpUpdateGroup,
		Outcome:   OutcomeSucceeded,
		Guarantee: GuaranteeVerified,
		ETag:      view.ETag,
		Resource:  &view,
	}, nil
}

// Delete removes an empty child group on the isolated asyncGate lane so ordinary
// read traffic on gate stays responsive while KSC finalizes RemoveGroup.
func (g *Groups) Delete(ctx context.Context, ref GroupRef, opts WriteOptions) (out WriteOutcome[GroupView], resultErr error) {
	c, err := g.requireClient()
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if ctx == nil {
		return WriteOutcome[GroupView]{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	refs := []string{ref.String()}
	defer func() {
		out.Race = coreWriteRace(out.Operation)
		c.auditWrite(ctx, trace, OpDeleteGroup, refs, out.Outcome, out.Guarantee, resultErr)
	}()

	if err := c.authorize(ctx, Intent{Operation: OpDeleteGroup, Impact: ImpactDestructive, TargetGeneration: c.generation}); err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if err := c.requireWriteETag(OpDeleteGroup, opts.IfMatch); err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if ref.IsZero() {
		return WriteOutcome[GroupView]{}, apiError(ErrInvalidRequest, "group ref is required", nil)
	}

	wait := opts.MaxWait
	if wait <= 0 {
		wait = 30 * time.Second
	}
	asyncCtx, finishAsync, err := c.beginAsync(ctx, wait)
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	defer finishAsync()

	_, childID, isChild, err := decodeGroupRef(c.key, c.generation, ref)
	if err != nil {
		return WriteOutcome[GroupView]{}, err
	}
	if !isChild {
		return WriteOutcome[GroupView]{}, apiError(ErrConflict, "root groups cannot be deleted", nil)
	}

	// Acquire gate briefly to read/verify ETag and initiate RemoveGroup, then
	// release gate BEFORE polling AsyncActionStateChecker on asyncGate.
	var actionGUID string
	var sessionID string
	var runner *kscapi.AsyncActionRunner
	if err := func() error {
		opCtx, finish, err := c.begin(asyncCtx)
		if err != nil {
			return err
		}
		defer finish()

		budget := c.budget()
		if err := c.authorize(opCtx, Intent{Operation: OpDeleteGroup, Impact: ImpactDestructive, TargetGeneration: c.generation, RequestedGroup: new(ref), ResolvedGroupID: new(childID)}); err != nil {
			return err
		}
		before, err := c.native.GetGroupDetails(opCtx, budget, trace.ID, childID)
		if err != nil {
			return upstreamError("could not read group before delete", err)
		}
		if before.ParentID < 0 {
			return upstreamError("could not read group parent before delete", kscapi.ErrMalformedResponse)
		}
		currentETag, err := GroupFingerprintETag(before.ParentID, before.Name)
		if err != nil {
			return apiError(ErrInternalError, "could not compute group ETag", err)
		}
		if !opts.IfMatch.IsZero() && !opts.IfMatch.Equal(currentETag) {
			return apiError(ErrPreconditionFailed, "group state changed since last read", nil)
		}
		actionGUID, sessionID, runner, err = c.native.StartRemoveGroupOnRunner(opCtx, budget, trace.ID, childID)
		if err != nil {
			return upstreamError("could not start group deletion", err)
		}
		return nil
	}(); err != nil {
		if coreWriteUncertain(err) {
			return uncertainCoreWrite[GroupView](OpDeleteGroup, "/v1/groups/"+ref.String(), err)
		}
		return WriteOutcome[GroupView]{}, err
	}

	defer runner.Close()
	res, err := runner.Poll(asyncCtx, sessionID, actionGUID, nil)
	if err != nil {
		return WriteOutcome[GroupView]{
			Operation: OpDeleteGroup,
			Outcome:   OutcomeUnknown,
			Reconcile: &ReconcileHint{Method: "GET", Href: "/v1/groups/" + ref.String()},
		}, apiError(ErrOutcomeUnknown, "group deletion outcome could not be confirmed", err)
	}
	if res.Outcome == kscapi.ActionFailed {
		if kscapi.IsGroupNotEmptyState(res.StateData) {
			return WriteOutcome[GroupView]{}, apiError(ErrConflict, "group is not empty", kscapi.ErrGroupNotEmpty)
		}
		return WriteOutcome[GroupView]{}, apiError(ErrUpstreamError, "group deletion failed", nil)
	}
	if res.Outcome != kscapi.ActionSucceeded {
		return WriteOutcome[GroupView]{
			Operation: OpDeleteGroup,
			Outcome:   OutcomeUnknown,
			Reconcile: &ReconcileHint{Method: "GET", Href: "/v1/groups/" + ref.String()},
		}, apiError(ErrOutcomeUnknown, "group deletion did not finalize cleanly", nil)
	}
	return WriteOutcome[GroupView]{
		Operation: OpDeleteGroup,
		Outcome:   OutcomeSucceeded,
		Guarantee: GuaranteeVerified,
	}, nil
}

func (c *Client) requiresWriteETag(op Operation) bool {
	desc, ok := LookupDescriptor(op)
	return ok && c.capabilities.RequiresIfMatch(desc)
}
func (c *Client) requireWriteETag(op Operation, tag ETag) error {
	if c.requiresWriteETag(op) && tag.IsZero() {
		return apiError(ErrPreconditionRequired, "If-Match is required", nil)
	}
	return nil
}

// uncertainCoreWrite preserves the dispatch boundary when the native reply was lost.
func uncertainCoreWrite[T any](op Operation, href string, err error) (WriteOutcome[T], error) {
	return WriteOutcome[T]{Operation: op, Outcome: OutcomeUnknown, Reconcile: &ReconcileHint{Method: "GET", Href: href}}, apiError(ErrOutcomeUnknown, "write outcome could not be confirmed", err)
}
func coreWriteUncertain(err error) bool {
	var transport *kscapi.TransportError
	return errors.As(err, &transport) && transport.ReplayUnsafe && transport.PxgError == nil
}

// Fingerprints detect stale reads but cannot make the native write conditional.
func coreWriteRace(op Operation) string {
	desc, ok := LookupDescriptor(op)
	if ok && desc.Precondition == PreconditionFingerprint {
		return "possible"
	}
	return ""
}
