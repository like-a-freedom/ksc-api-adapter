package kscapiadapter

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// CapabilityPolicyConfig defines operator capability switches for one target.
// An empty configuration permits read operations only.
type CapabilityPolicyConfig struct {
	TargetGeneration  string
	AllowedImpacts    []Impact
	AllowOperations   []string
	DenyOperations    []string
	RequireIfMatchFor []Impact
}

// CapabilityPolicy enforces operator capability switches and mandatory If-Match
// rules identically for direct Go callers and the HTTP boundary.
type CapabilityPolicy struct {
	targetGeneration string
	allowedImpacts   map[Impact]bool
	allowPatterns    []string
	denyPatterns     []string
	requireIfMatch   map[Impact]bool
}

// NewCapabilityPolicy validates and snapshots a CapabilityPolicy configuration.
func NewCapabilityPolicy(cfg CapabilityPolicyConfig) (*CapabilityPolicy, error) {
	if strings.TrimSpace(cfg.TargetGeneration) == "" {
		return nil, errors.New("capability policy requires target generation")
	}
	allowedImpacts := make(map[Impact]bool)
	if len(cfg.AllowedImpacts) == 0 {
		allowedImpacts[ImpactRead] = true
	} else {
		for _, imp := range cfg.AllowedImpacts {
			if !imp.valid() {
				return nil, fmt.Errorf("invalid allowed impact %q", imp)
			}
			allowedImpacts[imp] = true
		}
	}
	requireIfMatch := make(map[Impact]bool, len(cfg.RequireIfMatchFor))
	for _, imp := range cfg.RequireIfMatchFor {
		if !imp.valid() || imp == ImpactRead {
			return nil, fmt.Errorf("invalid require_if_match_for impact %q", imp)
		}
		requireIfMatch[imp] = true
	}
	allowPatterns, err := validatePatterns(cfg.AllowOperations)
	if err != nil {
		return nil, fmt.Errorf("invalid allow_operations: %w", err)
	}
	denyPatterns, err := validatePatterns(cfg.DenyOperations)
	if err != nil {
		return nil, fmt.Errorf("invalid deny_operations: %w", err)
	}
	return &CapabilityPolicy{
		targetGeneration: cfg.TargetGeneration,
		allowedImpacts:   allowedImpacts,
		allowPatterns:    allowPatterns,
		denyPatterns:     denyPatterns,
		requireIfMatch:   requireIfMatch,
	}, nil
}

// Verify Authorize matches Authorizer at compile time.
var _ Authorizer = (*CapabilityPolicy)(nil).Authorize

// AllowsMutations reports whether any non-read impact or operation is enabled.
func (p *CapabilityPolicy) AllowsMutations() bool {
	if p == nil {
		return false
	}
	for _, d := range descriptors().all {
		if d.Impact != ImpactRead && p.allows(d.ID, d.Impact) {
			return true
		}
	}
	return false
}

// Authorize implements Authorizer. Explicit deny always wins over explicit allow,
// which overrides AllowedImpacts. Wrong target generation is always denied.
func (p *CapabilityPolicy) Authorize(_ context.Context, intent Intent) error {
	if p == nil || intent.TargetGeneration != p.targetGeneration {
		return ErrPolicyDenied
	}
	idx := descriptors()
	i, ok := idx.byID[intent.Operation]
	if !ok || idx.all[i].Impact != intent.Impact || !p.allows(intent.Operation, intent.Impact) {
		return ErrPolicyDenied
	}
	return nil
}

func (p *CapabilityPolicy) allows(operation Operation, impact Impact) bool {
	op := string(operation)
	if !availableOperation(operation) {
		return false
	}
	// Numeric child IDs have no immutable identity witness across restores.
	// Broad impact switches alone cannot opt into this risk.
	switch operation {
	case OpUpdateGroup, OpDeleteGroup, OpCreateGroup:
		alias := "groups.child." + strings.TrimPrefix(op, "groups.")
		if matchesAny(p.denyPatterns, alias) || matchesAny(p.denyPatterns, op) {
			return false
		}
		for _, pat := range p.allowPatterns {
			if pat == alias || pat == "groups.child.*" || pat == op {
				return true
			}
		}
		return false
	}
	if matchesAny(p.denyPatterns, op) {
		return false
	}
	if matchesAny(p.allowPatterns, op) {
		return true
	}
	if impact != "" && p.allowedImpacts[impact] {
		return true
	}
	return false
}

// Do not dispatch password changes without verified protection or update an
// incident without a verified projection of its writable state.
func availableOperation(op Operation) bool {
	switch op {
	case OpUpdateCredPasswords, OpSecurityPolicyChangeUserPassword, OpUpdateIncident:
		return false
	}
	return true
}

// RequiresIfMatch reports whether a descriptor must carry If-Match under this policy.
func (p *CapabilityPolicy) RequiresIfMatch(desc OperationDescriptor) bool {
	if p == nil || desc.Impact == ImpactRead || desc.Precondition == PreconditionNone {
		return false
	}
	return p.requireIfMatch[desc.Impact]
}

func validatePatterns(patterns []string) ([]string, error) {
	out := make([]string, 0, len(patterns))
	for _, pat := range patterns {
		if pat == "" || pat == "*" {
			return nil, fmt.Errorf("pattern %q is not allowed", pat)
		}
		if strings.Contains(pat, "*") {
			prefix, ok := strings.CutSuffix(pat, ".*")
			if !ok || prefix == "" || strings.Contains(prefix, "*") {
				return nil, fmt.Errorf("wildcard pattern %q must use domain.*", pat)
			}
		} else if !strings.Contains(pat, ".") || strings.HasPrefix(pat, ".") || strings.HasSuffix(pat, ".") {
			return nil, fmt.Errorf("operation pattern %q must be dotted", pat)
		}
		out = append(out, pat)
	}
	return out, nil
}

func matchesAny(patterns []string, op string) bool {
	for _, pat := range patterns {
		if prefix, isWildcard := strings.CutSuffix(pat, ".*"); isWildcard {
			if strings.HasPrefix(op, prefix+".") {
				return true
			}
			continue
		}
		if op == pat {
			return true
		}
	}
	return false
}
