package kscapi

import (
	"context"
	jsontext "encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"math"
)

// MaterializeAccessor owns creation, bounded reads and release in the current
// serialized session. No live accessor is returned to the caller.
func (c *Client) MaterializeAccessor(ctx context.Context, budget *Budget, traceID [16]byte, maxRows int, create func() (AccessorHandle, error)) (out AccessorHandle, err error) {
	if maxRows <= 0 {
		return out, ErrInvalidTransportCfg
	}
	if !budget.CanAcquire() {
		return out, ErrBudgetExceeded
	}
	handle, err := create()
	if handle.Accessor == "" {
		var transport *TransportError
		if errors.As(err, &transport) && transport.PxgError == nil && transport.Phase != "validation" && transport.Phase != "budget" && transport.AuthKind == AuthNone {
			cleanupCtx, cancel := c.cleanupContext(ctx)
			defer cancel()
			closeErr := c.endSession(cleanupCtx, budget, traceID, c.sessionID, true)
			c.discardSession()
			return out, errors.Join(err, ErrUnconfirmedAccessor, closeErr)
		}
		if err == nil {
			err = ErrMalformedResponse
		}
		return out, err
	}
	defer func() { err = errors.Join(err, c.releaseAccessor(ctx, budget, traceID, handle.Accessor)) }()
	if err != nil {
		return out, err
	}
	var count int64
	_, err = c.doRPC(ctx, budget, traceID, rpcRequest{method: MethodGetItemsCount, sessionID: c.sessionID, phase: "request", replayUnsafe: true, payload: map[string]any{"strAccessor": handle.Accessor}, decode: func(env Envelope) error {
		value, present, isNull, err := DecodePxgInt64(env.PxgRetVal)
		if err != nil || !present || isNull || value < 0 || value > math.MaxInt32 {
			return ErrMalformedResponse
		}
		count = value
		return nil
	}})
	if err != nil {
		return out, err
	}
	out.Count = count
	limit := min(int(count), maxRows)
	out.Items = make([]jsontext.Value, 0, limit)
	for len(out.Items) < limit {
		want := min(limit-len(out.Items), 100)
		var rows []jsontext.Value
		_, err = c.doRPC(ctx, budget, traceID, rpcRequest{method: MethodGetItemsChunk, sessionID: c.sessionID, phase: "request", replayUnsafe: true, payload: map[string]any{"strAccessor": handle.Accessor, "nStart": len(out.Items), "nCount": want}, decode: func(env Envelope) error {
			actual, present, isNull, err := DecodePxgInt64(env.PxgRetVal)
			if err != nil || !present || isNull || actual <= 0 || actual > int64(want) {
				return ErrMalformedResponse
			}
			var chunk struct {
				Rows []jsontext.Value `json:"KLCSP_ITERATOR_ARRAY"`
			}
			if err := json.Unmarshal(env.Chunk, &chunk); err != nil || len(chunk.Rows) != int(actual) {
				return ErrMalformedResponse
			}
			for _, raw := range chunk.Rows {
				var row struct {
					Type  string                    `json:"type"`
					Value map[string]jsontext.Value `json:"value"`
				}
				if err := json.Unmarshal(raw, &row); err != nil || row.Type != "params" || row.Value == nil {
					return ErrMalformedResponse
				}
			}
			rows = chunk.Rows
			return nil
		}})
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, rows...)
	}
	out.HasMore = int64(len(out.Items)) < out.Count
	return out, nil
}
