// Package precondition binds the HTTP pipeline's completed If-Match check to
// one operation and policy. It never grants access or replaces authorization.
package precondition

import "context"

type key struct{}

type check struct {
	policy    any
	operation string
}

// Checked is called only after resolving the target and comparing strong ETags.
func Checked[P any](ctx context.Context, policy *P, operation string) context.Context {
	return context.WithValue(ctx, key{}, check{policy: policy, operation: operation})
}

// Matches prevents unversioned facade calls from skipping a required check.
func Matches[P any](ctx context.Context, policy *P, operation string) bool {
	c, ok := ctx.Value(key{}).(check)
	return ok && policy != nil && c.policy == policy && c.operation == operation
}
