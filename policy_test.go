package kscapiadapter_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func TestCapabilityPolicyDefaultIsReadOnly(t *testing.T) {
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration: "gen-1",
	})
	if err != nil {
		t.Fatalf("NewCapabilityPolicy: %v", err)
	}
	ctx := context.Background()
	if err := policy.Authorize(ctx, adapter.Intent{Operation: adapter.OpListGroupRoots, TargetGeneration: "gen-1", Impact: adapter.ImpactRead}); err != nil {
		t.Fatalf("read should be allowed by default: %v", err)
	}
	if err := policy.Authorize(ctx, adapter.Intent{Operation: "devices.move", TargetGeneration: "gen-1", Impact: adapter.ImpactUpdate}); !errors.Is(err, adapter.ErrPolicyDenied) {
		t.Fatalf("update should be denied by default, got %v", err)
	}
	if err := policy.Authorize(ctx, adapter.Intent{Operation: "groups.delete", TargetGeneration: "gen-1", Impact: adapter.ImpactDestructive}); !errors.Is(err, adapter.ErrPolicyDenied) {
		t.Fatalf("destructive should be denied by default, got %v", err)
	}
	if err := policy.Authorize(ctx, adapter.Intent{Operation: adapter.OpListGroupRoots, TargetGeneration: "gen-2", Impact: adapter.ImpactRead}); !errors.Is(err, adapter.ErrPolicyDenied) {
		t.Fatalf("wrong generation should be denied, got %v", err)
	}
}

func TestCapabilityPolicySwitchesAndWildcards(t *testing.T) {
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration:  "gen-1",
		AllowedImpacts:    []adapter.Impact{adapter.ImpactRead, adapter.ImpactUpdate},
		AllowOperations:   []string{"tasks.run"},
		DenyOperations:    []string{"groups.*", "devices.delete_unassigned"},
		RequireIfMatchFor: []adapter.Impact{adapter.ImpactUpdate, adapter.ImpactDestructive},
	})
	if err != nil {
		t.Fatalf("NewCapabilityPolicy: %v", err)
	}
	ctx := context.Background()
	cases := []struct {
		name    string
		intent  adapter.Intent
		allowed bool
	}{
		{"allowed read", adapter.Intent{Operation: adapter.OpGetDevice, TargetGeneration: "gen-1", Impact: adapter.ImpactRead}, true},
		{"allowed update", adapter.Intent{Operation: "devices.move", TargetGeneration: "gen-1", Impact: adapter.ImpactUpdate}, true},
		{"explicit allow overrides impact", adapter.Intent{Operation: "tasks.run", TargetGeneration: "gen-1", Impact: adapter.ImpactExecute}, true},
		{"explicit deny beats allowed impact", adapter.Intent{Operation: "groups.update", TargetGeneration: "gen-1", Impact: adapter.ImpactUpdate}, false},
		{"unlisted execute denied", adapter.Intent{Operation: "tasks.cancel", TargetGeneration: "gen-1", Impact: adapter.ImpactExecute}, false},
		{"destructive denied", adapter.Intent{Operation: "devices.delete_unassigned", TargetGeneration: "gen-1", Impact: adapter.ImpactDestructive}, false},
		{"empty impact defaults to denied for unknown op", adapter.Intent{Operation: "tasks.unknown", TargetGeneration: "gen-1"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := policy.Authorize(ctx, tc.intent)
			if tc.allowed && err != nil {
				t.Fatalf("expected allowed, got %v", err)
			}
			if !tc.allowed && err == nil {
				t.Fatal("expected denied, got nil")
			}
		})
	}

	if !policy.RequiresIfMatch(adapter.OperationDescriptor{Impact: adapter.ImpactUpdate, Precondition: adapter.PreconditionFingerprint}) {
		t.Fatal("expected update with fingerprint to require If-Match")
	}
	if policy.RequiresIfMatch(adapter.OperationDescriptor{Impact: adapter.ImpactUpdate, Precondition: adapter.PreconditionNone}) {
		t.Fatal("precondition=none must never require If-Match")
	}
	if policy.RequiresIfMatch(adapter.OperationDescriptor{Impact: adapter.ImpactRead, Precondition: adapter.PreconditionFingerprint}) {
		t.Fatal("read must never require If-Match")
	}
}

func TestCapabilityPolicyValidation(t *testing.T) {
	if _, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{}); err == nil {
		t.Fatal("expected error for missing target generation")
	}
	if _, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration: "gen-1",
		AllowedImpacts:   []adapter.Impact{"bogus"},
	}); err == nil {
		t.Fatal("expected error for invalid impact")
	}
	if _, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{
		TargetGeneration: "gen-1",
		AllowOperations:  []string{"*"},
	}); err == nil {
		t.Fatal("expected error for bare wildcard allow pattern")
	}
}

func TestCapabilityPolicyHonorsDescriptorImpactAndChildOptIn(t *testing.T) {
	for _, tc := range []struct {
		name        string
		allow, deny []string
		want        bool
	}{
		{"broad impact only", nil, nil, false},
		{"broad group allow", []string{"groups.*"}, nil, false},
		{"explicit child", []string{"groups.child.*"}, nil, true},
		{"explicit operation", []string{"groups.update"}, nil, true},
		{"canonical deny", []string{"groups.child.*"}, []string{"groups.update"}, false},
		{"child deny", []string{"groups.update"}, []string{"groups.child.*"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{TargetGeneration: "gen", AllowedImpacts: []adapter.Impact{adapter.ImpactRead, adapter.ImpactUpdate, adapter.ImpactExecute}, AllowOperations: tc.allow, DenyOperations: tc.deny})
			if err != nil {
				t.Fatal(err)
			}
			check := func(op adapter.Operation, impact adapter.Impact, want bool) {
				t.Helper()
				err := p.Authorize(t.Context(), adapter.Intent{Operation: op, TargetGeneration: "gen", Impact: impact})
				if (err == nil) != want {
					t.Errorf("%s %s allowed=%t want %t", op, impact, err == nil, want)
				}
			}
			check(adapter.OpUpdateGroup, adapter.ImpactUpdate, tc.want)
			check(adapter.OpUpdateGroup, adapter.ImpactRead, false)
			check("not.registered", adapter.ImpactRead, false)
			check(adapter.OpUpdateCredPasswords, adapter.ImpactExecute, false)
			check(adapter.OpSecurityPolicyChangeUserPassword, adapter.ImpactUpdate, false)
			check(adapter.OpUpdateIncident, adapter.ImpactUpdate, false)
		})
	}
}

func TestCancellationIsNeverReadOnly(t *testing.T) {
	policy, err := adapter.NewCapabilityPolicy(adapter.CapabilityPolicyConfig{TargetGeneration: "gen"})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range adapter.AllDescriptors() {
		if !strings.Contains(strings.ToLower(d.OpenAPIOperationID), "cancel") {
			continue
		}
		if d.Impact == adapter.ImpactRead || policy.Authorize(t.Context(), adapter.Intent{Operation: d.ID, Impact: d.Impact, TargetGeneration: "gen"}) == nil {
			t.Errorf("%s is available under the default policy", d.ID)
		}
	}
}
