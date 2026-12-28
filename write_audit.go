package kscapiadapter

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

func (c *Client) auditWrite(ctx context.Context, trace *telemetry.Trace, op Operation, refs []string, outcome Outcome, guarantee Guarantee, err error) {
	if c.auditSink == nil {
		return
	}
	desc, ok := LookupDescriptor(op)
	if !ok {
		return
	}
	status, code := auditStatus(op, outcome, err)
	if outcome == "" {
		outcome = OutcomeRejected
	}
	// A Go caller may have parsed an untrusted reference before authorization.
	// Do not copy unverified input into the audit channel.
	for _, raw := range refs {
		if _, ok := c.VerifyDeviceRef(raw); ok {
			continue
		}
		if _, ok := c.VerifyGroupRef(raw); !ok {
			refs = nil
			break
		}
	}

	ev := AuditEvent{
		Time:        time.Now().UTC(),
		RequestID:   trace.RequestID,
		TraceID:     trace.TraceID(),
		OperationID: op,
		Impact:      desc.Impact,
		TargetRefs:  refs,
		Outcome:     outcome,
		Guarantee:   guarantee,
		HTTPStatus:  status,
		ErrorCode:   code,
	}
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.limits.CleanupTimeout)
	defer cancel()
	if err := c.auditSink(auditCtx, ev); err != nil {
		slog.WarnContext(auditCtx, "audit_write_failed", "request_id", trace.RequestID, "operation_id", string(op))
	}
}

func auditStatus(op Operation, outcome Outcome, err error) (int, ErrorCode) {
	if err == nil {
		if op == OpCreateGroup {
			return 201, ""
		}
		if op == OpRunTask && outcome == OutcomeAccepted {
			return 202, ""
		}
		return 200, ""
	}
	if errors.Is(err, context.DeadlineExceeded) && outcome == OutcomeUnknown {
		return 504, ErrOutcomeUnknown
	}
	var apiErr *Error
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case ErrForbidden:
			return 403, apiErr.Code
		case ErrNotFound:
			return 404, apiErr.Code
		case ErrConflict:
			return 409, apiErr.Code
		case ErrPreconditionFailed:
			return 412, apiErr.Code
		case ErrPreconditionRequired:
			return 428, apiErr.Code
		case ErrInvalidRequest, ErrInvalidReference:
			return 400, apiErr.Code
		case ErrTimeout:
			return 504, apiErr.Code
		default:
			return 502, apiErr.Code
		}
	}
	return 502, ErrUpstreamError
}
