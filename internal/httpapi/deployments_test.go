package httpapi

import (
	"encoding/json"
	"testing"

	adapter "github.com/like-a-freedom/ksc-api-adapter"
)

func TestAdministrationPreviewWireHasPolicyAndExactCounts(t *testing.T) {
	additional, missing := 476, 0
	preview := adapter.DeploymentRunPreview{
		AssignmentMode:  "exact_targets",
		SelectedCount:   24,
		AdditionalCount: &additional,
		MissingCount:    &missing,
		CanRun:          false,
		WouldBeAllowed:  false,
		BlockingReason:  "fixed_assignment_does_not_match_selected_targets",
	}
	raw, err := json.Marshal(preview)
	if err != nil {
		t.Fatalf("marshal preview: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if got["selected_count"] != float64(24) || got["additional_count"] != float64(476) || got["missing_count"] != float64(0) {
		t.Fatalf("exact counts were lost from wire preview: %s", raw)
	}
	if allowed, ok := got["would_be_allowed"].(bool); !ok || allowed {
		t.Fatalf("read-only policy result should be explicit false: %s", raw)
	}
}

func TestTaskControlRequiresConfirmedCurrentState(t *testing.T) {
	cases := []struct {
		name   string
		action string
		stats  adapter.TaskControlCounters
		wantOK bool
	}{
		{name: "suspend running", action: "suspend", stats: adapter.TaskControlCounters{Running: 1, AvailableCounters: []string{"Running"}}, wantOK: true},
		{name: "suspend unknown", action: "suspend", stats: adapter.TaskControlCounters{Running: 1}, wantOK: false},
		{name: "resume paused", action: "resume", stats: adapter.TaskControlCounters{Paused: 1, AvailableCounters: []string{"Paused"}}, wantOK: true},
		{name: "cancel running", action: "cancel", stats: adapter.TaskControlCounters{Running: 1, Paused: 0, AvailableCounters: []string{"Running", "Paused"}}, wantOK: true},
		{name: "cancel paused", action: "cancel", stats: adapter.TaskControlCounters{Running: 0, Paused: 2, AvailableCounters: []string{"Running", "Paused"}}, wantOK: true},
		{name: "cancel counters incomplete", action: "cancel", stats: adapter.TaskControlCounters{Running: 1, AvailableCounters: []string{"Running"}}, wantOK: false},
		{name: "cancel scheduled only", action: "cancel", stats: adapter.TaskControlCounters{Scheduled: 1, AvailableCounters: []string{"Scheduled"}}, wantOK: false},
		{name: "cancel idle", action: "cancel", stats: adapter.TaskControlCounters{Running: 0, Scheduled: 0, Paused: 0, AvailableCounters: []string{"Running", "Scheduled", "Paused"}}, wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := taskControlStateError(tc.stats, tc.action)
			if (err == nil) != tc.wantOK {
				t.Fatalf("task control state error = %v, wantOK=%v", err, tc.wantOK)
			}
		})
	}
}
