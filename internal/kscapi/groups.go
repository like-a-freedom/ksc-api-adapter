package kscapi

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// ErrGroupNotEmpty is returned when KSC rejects deleting a group that still has
// child groups or devices (observed KLBLAG_ERROR_CODE 1219 on KSC 17.0.0.3992).
var ErrGroupNotEmpty = errors.New("kscapi: group is not empty")

// GroupDetails holds the live-verified HostGroup.GetGroupInfoEx and FindGroups fields.
type GroupDetails struct {
	ID              int
	ParentID        int // -1 when KSC omits the parent field.
	Name            string
	CreationDate    *time.Time
	LastUpdate      *time.Time
	ChildGroupCount *int
	ChildHostCount  *int
}

// GroupSearchResult holds bounded direct-child group results and cleanup outcome.
type GroupSearchResult struct {
	Rows       []GroupDetails
	Exhausted  bool // The call started at offset zero and reached the end of the result set.
	HasMore    bool
	CleanupErr error
}

var groupDetailAttrs = []string{
	"id",
	AttrGroupParentID,
	AttrGroupName,
	AttrGroupCreated,
	AttrGroupUpdated,
	AttrGroupChildGrp,
	AttrGroupChildHst,
}

// GetGroupDetails reads full verified metadata for one group ID.
func (c *Client) GetGroupDetails(ctx context.Context, budget *Budget, traceID [16]byte, groupID int) (GroupDetails, error) {
	if groupID < 0 {
		return GroupDetails{}, transportErr(MethodGetGroupInfoEx, "validation", true, ErrMalformedResponse)
	}
	var out GroupDetails
	_, err := c.call(ctx, budget, traceID, rpcRequest{
		method: MethodGetGroupInfoEx,
		payload: map[string]any{
			"nGroupId":       groupID,
			"pArrAttributes": groupDetailAttrs,
		},
		decode: func(env Envelope) error {
			var params map[string]jsontext.Value
			if err := json.Unmarshal(env.PxgRetVal, &params); err != nil || params == nil {
				return ErrMalformedResponse
			}
			det, err := decodeGroupDetails(params)
			if err != nil || det.ID != groupID {
				return ErrMalformedResponse
			}
			out = det
			return nil
		},
	})
	return out, err
}

// FindChildGroups lists direct child groups under parentID with bounded traversal
// and guaranteed ChunkAccessor release.
func (c *Client) FindChildGroups(ctx context.Context, budget *Budget, traceID [16]byte, parentID, rowsLimit, lifetimeSec int) (result GroupSearchResult, err error) {
	return c.FindChildGroupsPage(ctx, budget, traceID, parentID, 0, rowsLimit, lifetimeSec)
}

// FindChildGroupsPage lists one bounded direct-child group window. KSC creates
// a fresh ordered accessor per call; callers must request each page again.
func (c *Client) FindChildGroupsPage(ctx context.Context, budget *Budget, traceID [16]byte, parentID, offset, rowsLimit, lifetimeSec int) (result GroupSearchResult, err error) {
	if parentID < 0 || offset < 0 || offset > 99999 || rowsLimit <= 0 || lifetimeSec <= 0 || lifetimeSec > 7200 {
		return GroupSearchResult{}, transportErr(MethodFindGroups, "validation", true, ErrMalformedResponse)
	}
	if !budget.valid() {
		return GroupSearchResult{}, transportErr(MethodFindGroups, "budget", true, ErrInvalidBudget)
	}
	if !budget.CanAcquire() {
		return GroupSearchResult{}, transportErr(MethodFindGroups, "budget", true, ErrBudgetExceeded)
	}
	defer func() {
		if transportAuthKind(err) == AuthSessionExpired {
			c.discardSession()
		}
	}()
	payload := map[string]any{
		"wstrFilter":        fmt.Sprintf("(%s = %d)", AttrGroupParentID, parentID),
		"vecFieldsToReturn": groupDetailAttrs,
		"vecFieldsToOrder": []any{
			map[string]any{"type": "params", "value": map[string]any{"Name": "id", "Asc": true}},
		},
		"pParams": map[string]any{
			ParamCurVSOnly:  true,
			ParamSlaveDepth: 0,
		},
		"lMaxLifeTime": lifetimeSec,
	}
	var found collection
	rpc, err := c.call(ctx, budget, traceID, rpcRequest{method: MethodFindGroups, payload: payload, decode: found.decode})
	if err != nil {
		if accessor, ok, _, decodeErr := decodeAttribute[string](rpc.envelope.Accessor); decodeErr == nil && ok {
			found.Accessor = accessor
		}
		var failure *TransportError
		if rpc.attempted && found.Accessor == "" && errors.As(err, &failure) && failure.PxgError == nil &&
			(failure.HTTPStatus == 0 || failure.HTTPStatus == 200 || failure.HTTPStatus >= 500) {
			found.Unconfirmed = true
		}
	}
	if found.Accessor != "" {
		defer func() { result.CleanupErr = c.releaseAccessor(ctx, budget, traceID, found.Accessor) }()
	} else if found.Unconfirmed {
		cleanupCtx, cancel := c.cleanupContext(ctx)
		defer cancel()
		closeErr := c.endSession(cleanupCtx, budget, traceID, c.sessionID, true)
		c.discardSession()
		result.CleanupErr = errors.Join(ErrUnconfirmedAccessor, closeErr)
	}
	if err != nil {
		return result, err
	}
	if offset >= found.Count {
		result.Rows = make([]GroupDetails, 0)
		result.Exhausted = offset == 0
		return result, nil
	}
	limit := min(rowsLimit, found.Count-offset)
	rows, chunkErr := c.getGroupChunk(ctx, budget, traceID, found.Accessor, offset, limit)
	if chunkErr != nil {
		return result, chunkErr
	}
	if len(rows) != limit {
		return result, transportErr(MethodGetItemsChunk, "decode", true, ErrMalformedResponse)
	}
	result.Rows = rows
	result.HasMore = offset+len(rows) < found.Count
	result.Exhausted = offset == 0 && !result.HasMore
	return result, nil
}

func (c *Client) getGroupChunk(ctx context.Context, budget *Budget, traceID [16]byte, accessor string, start, count int) ([]GroupDetails, error) {
	var rows []GroupDetails
	_, err := c.doRPC(ctx, budget, traceID, rpcRequest{
		method: MethodGetItemsChunk, sessionID: c.sessionID, phase: "request", replayUnsafe: true,
		payload: map[string]any{"strAccessor": accessor, "nStart": start, "nCount": count},
		decode: func(env Envelope) error {
			actual, present, _, err := DecodePxgInt64(env.PxgRetVal)
			if err != nil || !present || actual < 0 || actual > int64(count) {
				return ErrMalformedResponse
			}
			var params struct {
				Rows jsontext.Value `json:"KLCSP_ITERATOR_ARRAY"`
			}
			if err := json.Unmarshal(env.Chunk, &params); err != nil {
				return ErrMalformedResponse
			}
			rows, err = decodeGroupRows(params.Rows, int(actual))
			return err
		},
	})
	if err != nil {
		return nil, err
	}
	c.lastUsedAt = c.cfg.Now()
	return rows, nil
}

// AddGroup creates a group under parentID. Note: live KSC 17.0.0.3992 returns
// the existing group ID when a group with the same name already exists under parentID.
func (c *Client) AddGroup(ctx context.Context, budget *Budget, traceID [16]byte, parentID int, name string) (int, error) {
	if parentID < 0 || strings.TrimSpace(name) == "" {
		return 0, transportErr(MethodAddGroup, "validation", true, ErrMalformedResponse)
	}
	var id int
	_, err := c.call(ctx, budget, traceID, rpcRequest{
		method: MethodAddGroup,
		payload: map[string]any{
			"pInfo": map[string]any{
				AttrGroupName:     name,
				AttrGroupParentID: parentID,
			},
		},
		decode: func(env Envelope) error {
			value, present, _, err := DecodePxgInt64(env.PxgRetVal)
			if err != nil || !present || value < 0 || value > math.MaxInt32 {
				return ErrMalformedResponse
			}
			id = int(value)
			return nil
		},
	})
	return id, err
}

// UpdateGroup renames a group using the live-verified nGroup parameter.
func (c *Client) UpdateGroup(ctx context.Context, budget *Budget, traceID [16]byte, groupID int, name string) error {
	if groupID < 0 || strings.TrimSpace(name) == "" {
		return transportErr(MethodUpdateGroup, "validation", true, ErrMalformedResponse)
	}
	_, err := c.call(ctx, budget, traceID, rpcRequest{
		method:       MethodUpdateGroup,
		replayUnsafe: true,
		payload: map[string]any{
			"nGroup": groupID,
			"pInfo": map[string]any{
				AttrGroupName: name,
			},
		},
	})
	return err
}

func removeGroupRequest(groupID int, actionGUID *string) rpcRequest {
	return rpcRequest{
		method:       MethodRemoveGroup,
		replayUnsafe: true,
		payload: map[string]any{
			"nGroup": groupID,
			"nFlags": 1,
		},
		decode: func(env Envelope) error {
			guid, present, isNull, err := decodeAttribute[string](env.ActionGUID)
			if err != nil || !present || isNull || guid == "" {
				return ErrMalformedResponse
			}
			*actionGUID = guid
			return nil
		},
	}
}

// StartRemoveGroupOnRunner creates the action on the dedicated socket that
// the returned runner will retain for polling. The owner still serializes
// session acquisition and creation with ordinary native operations.
func (c *Client) StartRemoveGroupOnRunner(ctx context.Context, budget *Budget, traceID [16]byte, groupID int) (actionGUID, sessionID string, runner *AsyncActionRunner, err error) {
	if groupID < 0 {
		return "", "", nil, transportErr(MethodRemoveGroup, "validation", true, ErrMalformedResponse)
	}
	if !budget.valid() {
		return "", "", nil, transportErr(MethodRemoveGroup, "budget", true, ErrInvalidBudget)
	}
	if c.passwordReject {
		return "", "", nil, &TransportError{Method: MethodStartSession, Phase: "authentication", AuthKind: AuthPasswordRejected, Err: ErrUnexpectedStatus}
	}
	if err := c.ensureSession(ctx, budget, traceID); err != nil {
		return "", "", nil, err
	}
	runner = c.NewAsyncActionRunner()
	if err := c.startRemoveGroupOnRunner(ctx, budget, traceID, runner, groupID, &actionGUID); err != nil {
		runner.Close()
		return "", "", nil, err
	}
	return actionGUID, c.sessionID, runner, nil
}

func (c *Client) startRemoveGroupOnRunner(ctx context.Context, budget *Budget, traceID [16]byte, runner *AsyncActionRunner, groupID int, actionGUID *string) error {
	runner.budget, runner.traceID = budget, traceID
	rpc := removeGroupRequest(groupID, actionGUID)
	rpc.sessionID, rpc.phase = c.sessionID, "request"
	dedicated := &Client{endpoint: c.endpoint, httpClient: runner.httpClient}
	if _, err := dedicated.doRPC(ctx, budget, traceID, rpc); err != nil {
		return err
	}
	c.lastUsedAt = c.cfg.Now()
	return nil
}

// IsGroupNotEmptyState reports whether finalized RemoveGroup pStateData carries
// KSC KLBLAG_ERROR_CODE 1219 ("Directory not empty").
func IsGroupNotEmptyState(raw jsontext.Value) bool {
	return isGroupNotEmptyState(raw)
}

// RemoveGroup deletes an empty group using live-verified nGroup and nFlags=1,
// polling strActionGuid via runner. Non-empty groups return ErrGroupNotEmpty.
func (c *Client) RemoveGroup(ctx context.Context, budget *Budget, traceID [16]byte, runner *AsyncActionRunner, groupID int) error {
	if groupID < 0 || runner == nil {
		return transportErr(MethodRemoveGroup, "validation", true, ErrMalformedResponse)
	}
	if !budget.valid() {
		return transportErr(MethodRemoveGroup, "budget", true, ErrInvalidBudget)
	}
	if c.passwordReject {
		return &TransportError{Method: MethodStartSession, Phase: "authentication", AuthKind: AuthPasswordRejected, Err: ErrUnexpectedStatus}
	}
	if err := c.ensureSession(ctx, budget, traceID); err != nil {
		return err
	}
	var actionGUID string
	err := c.startRemoveGroupOnRunner(ctx, budget, traceID, runner, groupID, &actionGUID)
	sessionID := c.sessionID
	if err != nil {
		return err
	}
	res, err := runner.Poll(ctx, sessionID, actionGUID, nil)
	if err != nil {
		return err
	}
	if res.Outcome == ActionSucceeded {
		return nil
	}
	if res.Outcome == ActionFailed {
		if isGroupNotEmptyState(res.StateData) {
			return ErrGroupNotEmpty
		}
		return fmt.Errorf("kscapi: remove group failed (action outcome %s)", res.Outcome)
	}
	return fmt.Errorf("kscapi: remove group outcome %s", res.Outcome)
}

func isGroupNotEmptyState(raw jsontext.Value) bool {
	if len(raw) == 0 {
		return false
	}
	var state struct {
		ErrorInfo struct {
			Value struct {
				Code int `json:"KLBLAG_ERROR_CODE"`
			} `json:"value"`
		} `json:"KLBLAG_ERROR_INFO"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return false
	}
	return state.ErrorInfo.Value.Code == 1219
}

func decodeGroupRows(raw jsontext.Value, count int) ([]GroupDetails, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	if start, err := dec.ReadToken(); err != nil || start.Kind() != '[' {
		return nil, ErrMalformedResponse
	}
	rows := make([]GroupDetails, 0, count)
	for range count {
		var item struct {
			Type  string                    `json:"type"`
			Value map[string]jsontext.Value `json:"value"`
		}
		if err := json.UnmarshalDecode(dec, &item); err != nil || item.Type != "params" || item.Value == nil {
			return nil, ErrMalformedResponse
		}
		row, err := decodeGroupDetails(item.Value)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	if dec.PeekKind() != ']' {
		return nil, ErrMalformedResponse
	}
	return rows, nil
}

func decodeGroupDetails(params map[string]jsontext.Value) (GroupDetails, error) {
	id, err := optionalInt(params["id"])
	if err != nil || id == nil {
		return GroupDetails{}, ErrMalformedResponse
	}
	parentID, err := optionalInt(params[AttrGroupParentID])
	if err != nil {
		return GroupDetails{}, ErrMalformedResponse
	}
	name, _, err := optionalString(params[AttrGroupName])
	if err != nil || name == nil {
		return GroupDetails{}, ErrMalformedResponse
	}
	det := GroupDetails{ID: *id, ParentID: -1, Name: *name}
	if parentID != nil {
		det.ParentID = *parentID
	}
	if det.CreationDate, _, err = optionalDateTime(params[AttrGroupCreated]); err != nil {
		return GroupDetails{}, err
	}
	if det.LastUpdate, _, err = optionalDateTime(params[AttrGroupUpdated]); err != nil {
		return GroupDetails{}, err
	}
	if det.ChildGroupCount, err = optionalInt(params[AttrGroupChildGrp]); err != nil {
		return GroupDetails{}, err
	}
	if det.ChildHostCount, err = optionalInt(params[AttrGroupChildHst]); err != nil {
		return GroupDetails{}, err
	}
	return det, nil
}
