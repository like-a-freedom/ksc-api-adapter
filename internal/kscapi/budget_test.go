package kscapi

import "testing"

func TestBudgetRemainingOrdinaryRPCs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		budget *Budget
		want   int
	}{
		{
			name:   "nil budget",
			budget: nil,
			want:   0,
		},
		{
			name:   "zero invalid budget",
			budget: &Budget{},
			want:   0,
		},
		{
			name:   "invalid used exceeds max",
			budget: &Budget{MaxRPCs: 4, MaxBytes: 100, ReserveRPCs: 1, UsedRPCs: 5},
			want:   0,
		},
		{
			name:   "invalid reserve exceeds max",
			budget: &Budget{MaxRPCs: 4, MaxBytes: 100, ReserveRPCs: 5},
			want:   0,
		},
		{
			name:   "fresh budget excludes reserve",
			budget: &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64},
			want:   15,
		},
		{
			name:   "ordinary calls consumed",
			budget: &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64, UsedRPCs: 8},
			want:   7,
		},
		{
			name:   "reserve calls do not reduce ordinary remaining",
			budget: &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64, UsedRPCs: 9, reserveRPCs: 1},
			want:   7,
		},
		{
			name:   "exhausted ordinary budget clamps to zero",
			budget: &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64, UsedRPCs: 15},
			want:   0,
		},
		{
			name:   "all calls including reserve spent",
			budget: &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64, UsedRPCs: 16, reserveRPCs: 1},
			want:   0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.budget.RemainingOrdinaryRPCs(); got != tc.want {
				t.Fatalf("RemainingOrdinaryRPCs() = %d, want %d", got, tc.want)
			}
		})
	}
}
