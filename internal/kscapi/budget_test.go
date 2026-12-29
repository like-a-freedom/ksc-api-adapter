package kscapi

import (
	"math"
	"testing"
)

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

func TestBudgetReserveForChunkedReads(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		budget      *Budget
		chunks      int
		wantOK      bool
		wantReserve int
	}{
		{
			name:   "nil budget",
			budget: nil,
			chunks: 1,
			wantOK: false,
		},
		{
			name:        "zero invalid budget",
			budget:      &Budget{},
			chunks:      1,
			wantOK:      false,
			wantReserve: 0,
		},
		{
			name:        "invalid used exceeds max",
			budget:      &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64, UsedRPCs: 17},
			chunks:      1,
			wantOK:      false,
			wantReserve: 1,
		},
		{
			name:        "zero chunks",
			budget:      &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64},
			chunks:      0,
			wantOK:      false,
			wantReserve: 1,
		},
		{
			name:        "negative chunks",
			budget:      &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64},
			chunks:      -2,
			wantOK:      false,
			wantReserve: 1,
		},
		{
			name:        "chunks overflow guard",
			budget:      &Budget{MaxRPCs: math.MaxInt, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64},
			chunks:      math.MaxInt,
			wantOK:      false,
			wantReserve: 1,
		},
		{
			name:        "single chunk fits under default budget",
			budget:      &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64, UsedRPCs: 8},
			chunks:      1,
			wantOK:      true,
			wantReserve: 1,
		},
		{
			name:        "two chunks raise reserve under default budget",
			budget:      &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64, UsedRPCs: 8},
			chunks:      2,
			wantOK:      true,
			wantReserve: 2,
		},
		{
			name:        "five chunks fail closed under default budget",
			budget:      &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64, UsedRPCs: 8},
			chunks:      5,
			wantOK:      false,
			wantReserve: 1,
		},
		{
			name:        "five chunks fit under larger budget",
			budget:      &Budget{MaxRPCs: 32, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64, UsedRPCs: 8},
			chunks:      5,
			wantOK:      true,
			wantReserve: 5,
		},
		{
			name:        "already consumed reserve slots accounted for",
			budget:      &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 64, UsedRPCs: 9, reserveRPCs: 1},
			chunks:      2,
			wantOK:      true,
			wantReserve: 3,
		},
		{
			name:        "existing higher reserve is preserved",
			budget:      &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 4, ReserveBytes: 64, UsedRPCs: 8},
			chunks:      1,
			wantOK:      true,
			wantReserve: 4,
		},
		{
			name:        "insufficient reserve bytes fails without mutating reserve",
			budget:      &Budget{MaxRPCs: 16, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 3, UsedRPCs: 0},
			chunks:      2,
			wantOK:      false,
			wantReserve: 1,
		},
		{
			name:        "exact RPC boundary fits",
			budget:      &Budget{MaxRPCs: 6, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 4, UsedRPCs: 0},
			chunks:      2,
			wantOK:      true,
			wantReserve: 2,
		},
		{
			name:        "one RPC short of boundary fails without mutating reserve",
			budget:      &Budget{MaxRPCs: 5, MaxBytes: 1024, ReserveRPCs: 1, ReserveBytes: 4, UsedRPCs: 0},
			chunks:      2,
			wantOK:      false,
			wantReserve: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := tc.budget.ReserveForChunkedReads(tc.chunks)
			if got != tc.wantOK {
				t.Fatalf("ReserveForChunkedReads(%d) = %v, want %v", tc.chunks, got, tc.wantOK)
			}
			if tc.budget != nil && tc.budget.ReserveRPCs != tc.wantReserve {
				t.Fatalf("ReserveRPCs = %d, want %d", tc.budget.ReserveRPCs, tc.wantReserve)
			}
		})
	}
}
