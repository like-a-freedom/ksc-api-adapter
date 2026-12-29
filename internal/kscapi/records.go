package kscapi

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"strings"
)

const (
	MethodViewOpen  = "/api/v1.0/SrvView.ResetIterator"
	MethodViewCount = "/api/v1.0/SrvView.GetRecordCount"
	MethodViewRange = "/api/v1.0/SrvView.GetRecordRange"
	MethodViewClose = "/api/v1.0/SrvView.ReleaseIterator"
)

// RecordWindow is a single range of a server-side collection. No identifier
// leaves the session that created it.
type RecordWindow struct {
	Rows       []map[string]jsontext.Value
	Total      int
	CleanupErr error
}

type recordSource struct {
	open, count, read, release string
	handle, container, rows    string
}

var serverView = recordSource{MethodViewOpen, MethodViewCount, MethodViewRange, MethodViewClose, "wstrIteratorId", "pRecords", "KLCSP_ITERATOR_ARRAY"}

// readRecords pins the session from acquisition through cleanup. A new login
// can make an expired iterator appear empty, so never replay a range request.
func (c *Client) readRecords(ctx context.Context, b *Budget, source recordSource, input map[string]any, offset, limit int) (out RecordWindow, err error) {
	if offset < 0 || offset > math.MaxInt32 || limit < 1 || limit > 100 {
		return out, ErrMalformedResponse
	}
	if !b.CanAcquire() {
		return out, ErrBudgetExceeded
	}
	ctx, trace := rpcTrace(ctx)
	var handle string
	opened, err := c.call(ctx, b, trace.ID, rpcRequest{method: source.open, payload: input, replayUnsafe: true, decodeRaw: func(raw []byte) error {
		m, e := taskDecodeObject(raw)
		if e != nil {
			return e
		}
		id, ok, _, e := decodeAttribute[string](m[source.handle])
		if e != nil || !ok || strings.TrimSpace(id) == "" {
			return ErrMalformedResponse
		}
		handle = id
		return nil
	}})
	if handle == "" {
		if opened.attempted && opened.envelope.PxgError == nil && c.sessionID != "" {
			clean, cancel := c.cleanupContext(ctx)
			defer cancel()
			out.CleanupErr = c.endSession(clean, b, trace.ID, c.sessionID, true)
			c.discardSession()
		}
		if err == nil {
			err = ErrMalformedResponse
		}
		return out, err
	}
	session := c.sessionID
	selector := map[string]any{source.handle: handle}
	defer func() {
		clean, cancel := c.cleanupContext(ctx)
		defer cancel()
		_, out.CleanupErr = c.doRPC(clean, b, trace.ID, rpcRequest{method: source.release, payload: selector, sessionID: session, phase: "release", replayUnsafe: true, reserve: true})
		if transportAuthKind(err) == AuthSessionExpired || out.CleanupErr != nil {
			c.discardSession()
		}
	}()
	if err != nil {
		return out, err
	}
	_, err = c.doRPC(ctx, b, trace.ID, rpcRequest{method: source.count, sessionID: session, payload: selector, phase: "request", replayUnsafe: true, decode: func(env Envelope) error {
		n, present, _, e := DecodePxgInt64(env.PxgRetVal)
		if e != nil || !present || n < 0 || n > math.MaxInt32 {
			return ErrMalformedResponse
		}
		out.Total = int(n)
		return nil
	}})
	if err != nil || offset >= out.Total {
		return out, err
	}
	size := min(limit, out.Total-offset)
	_, err = c.doRPC(ctx, b, trace.ID, rpcRequest{method: source.read, sessionID: session, phase: "request", replayUnsafe: true,
		payload: map[string]any{source.handle: handle, "nStart": offset, "nEnd": offset + size - 1},
		decodeRaw: func(raw []byte) error {
			m, e := taskDecodeObject(raw)
			if e != nil {
				return e
			}
			obj, e := taskUnwrapParamsOrObject(m[source.container])
			if e != nil {
				return e
			}
			rows, e := decodeRecordArray(obj[source.rows], size)
			if e != nil {
				return e
			}
			out.Rows = rows
			return nil
		}})
	return out, err
}

func decodeRecordArray(raw jsontext.Value, n int) ([]map[string]jsontext.Value, error) {
	if raw.Kind() != '[' {
		return nil, ErrMalformedResponse
	}
	var list []jsontext.Value
	if json.Unmarshal(raw, &list) != nil || len(list) != n {
		return nil, ErrMalformedResponse
	}
	rows := make([]map[string]jsontext.Value, 0, n)
	for _, item := range list {
		row, err := taskUnwrapParamsOrObject(item)
		if err != nil || len(row) == 0 {
			return nil, ErrMalformedResponse
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (c *Client) view(ctx context.Context, b *Budget, name, filter string, fields []string, order []EventOrderField, opts map[string]any, offset, limit int) (RecordWindow, error) {
	return c.readRecords(ctx, b, serverView, map[string]any{
		"wstrViewName": name, "wstrFilter": filter, "vecFieldsToReturn": fields,
		"vecFieldsToOrder": eventEncodeOrderFields(order), "pParams": opts, "lifetimeSec": 60,
	}, offset, limit)
}

func literal(value string) string { return strings.ReplaceAll(value, `"`, `""`) }
